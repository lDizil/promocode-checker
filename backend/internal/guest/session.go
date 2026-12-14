package guest

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/google/uuid"
)

const (
	CookieName = "pc_guest"
	TokenBytes = 32
	TokenLen   = 43 // base64.RawURLEncoding.EncodedLen(32)
)

var ErrSessionNotFound = errors.New("guest session not found")

type CookieState uint8

const (
	CookieAbsent CookieState = iota
	CookieValid
	CookieMalformed
	CookieDuplicate
)

type CookieInput struct {
	State    CookieState
	RawToken string
}

type Session struct {
	ID                 uuid.UUID
	CreatedAt          time.Time
	LastSeenAt         time.Time
	TokenRotatedAt     time.Time
	ExpiresAt          time.Time
	PrevTokenExpiresAt *time.Time
	MatchedPrev        bool
}

type CookieAction uint8

const (
	CookieActionNone CookieAction = iota
	CookieActionSet
	CookieActionClear
)

type ResolveResult struct {
	Session      Session
	Created      bool
	CookieAction CookieAction
	RawToken     string
}

// PreparedSession holds freshly generated token material and lifecycle timestamps
// so callers can persist a new guest session inside an existing database transaction.
type PreparedSession struct {
	RawToken  string
	TokenHash [32]byte
	Now       time.Time
	ExpiresAt time.Time
}

type Config struct {
	SessionTTL    time.Duration
	TouchInterval time.Duration
	RenewAfter    time.Duration
	RotateAfter   time.Duration
	RotateGrace   time.Duration
	Now           func() time.Time
}

type Repository interface {
	CreateGuestSession(ctx context.Context, tokenHash []byte, now, expiresAt time.Time) (Session, error)
	GetGuestSessionByTokenHash(ctx context.Context, tokenHash []byte, now time.Time) (Session, error)
	TouchGuestSession(ctx context.Context, id uuid.UUID, now, expiresAt time.Time, clearPrev bool) (Session, error)
	RotateGuestSessionToken(ctx context.Context, id uuid.UUID, currentHash, newHash []byte, now, prevExpiresAt, expiresAt time.Time) (Session, error)
	DeleteExpiredGuestSessions(ctx context.Context, cutoff time.Time, batchLimit int32) (int64, error)
}

type Service struct {
	repo       Repository
	cfg        Config
	randReader io.Reader
}

type cookieInputContextKey struct{}

func WithCookieInput(ctx context.Context, input CookieInput) context.Context {
	return context.WithValue(ctx, cookieInputContextKey{}, input)
}

func CookieInputFromContext(ctx context.Context) (CookieInput, bool) {
	if ctx == nil {
		return CookieInput{}, false
	}
	input, ok := ctx.Value(cookieInputContextKey{}).(CookieInput)
	return input, ok
}

func NewService(repo Repository, cfg Config) (*Service, error) {
	if repo == nil {
		return nil, errors.New("guest session repository is required")
	}
	if cfg.SessionTTL <= 0 {
		return nil, errors.New("guest session TTL must be positive")
	}
	if cfg.TouchInterval <= 0 {
		return nil, errors.New("guest touch interval must be positive")
	}
	if cfg.TouchInterval > cfg.RenewAfter {
		return nil, errors.New("guest touch interval must not exceed renew threshold")
	}
	if cfg.RenewAfter >= cfg.RotateAfter {
		return nil, errors.New("guest renew threshold must be less than rotate threshold")
	}
	if cfg.RotateAfter >= cfg.SessionTTL {
		return nil, errors.New("guest rotate threshold must be less than session TTL")
	}
	if cfg.RotateGrace <= 0 || cfg.RotateGrace >= cfg.RotateAfter {
		return nil, errors.New("guest rotate grace must be positive and less than rotate threshold")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}

	return &Service{
		repo:       repo,
		cfg:        cfg,
		randReader: rand.Reader,
	}, nil
}

func ValidateRawToken(raw string) bool {
	if len(raw) != TokenLen {
		return false
	}
	for i := range len(raw) {
		b := raw[i]
		isUpper := b >= 'A' && b <= 'Z'
		isLower := b >= 'a' && b <= 'z'
		isDigit := b >= '0' && b <= '9'
		isURLSpecial := b == '-' || b == '_'
		if !isUpper && !isLower && !isDigit && !isURLSpecial {
			return false
		}
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(raw)
	return err == nil && len(decoded) == TokenBytes
}

func HashToken(raw string) [32]byte {
	return sha256.Sum256([]byte(raw))
}

// Lookup validates rawToken and loads the active session without modifying timestamps or rotating tokens.
func (s *Service) Lookup(ctx context.Context, rawToken string) (Session, error) {
	if !ValidateRawToken(rawToken) {
		return Session{}, ErrSessionNotFound
	}
	now := s.cfg.Now().UTC()
	hash := HashToken(rawToken)
	return s.repo.GetGuestSessionByTokenHash(ctx, hash[:], now)
}

func (s *Service) Resolve(ctx context.Context, rawToken string) (ResolveResult, error) {
	if !ValidateRawToken(rawToken) {
		return ResolveResult{}, ErrSessionNotFound
	}

	now := s.cfg.Now().UTC()
	hash := HashToken(rawToken)

	sess, err := s.repo.GetGuestSessionByTokenHash(ctx, hash[:], now)
	if err != nil {
		return ResolveResult{}, err
	}
	if sess.MatchedPrev {
		return ResolveResult{
			Session:      sess,
			CookieAction: CookieActionNone,
		}, nil
	}

	clearPrev := sess.PrevTokenExpiresAt != nil && !sess.PrevTokenExpiresAt.After(now)

	if !now.Before(sess.TokenRotatedAt.Add(s.cfg.RotateAfter)) {
		return s.rotate(ctx, sess, hash[:], now)
	}

	if !sess.ExpiresAt.After(now.Add(s.cfg.SessionTTL - s.cfg.RenewAfter)) {
		updated, touchErr := s.repo.TouchGuestSession(ctx, sess.ID, now, now.Add(s.cfg.SessionTTL), clearPrev)
		if touchErr != nil {
			return ResolveResult{}, touchErr
		}
		return ResolveResult{
			Session:      updated,
			CookieAction: CookieActionSet,
			RawToken:     rawToken,
		}, nil
	}

	if clearPrev || !now.Before(sess.LastSeenAt.Add(s.cfg.TouchInterval)) {
		updated, touchErr := s.repo.TouchGuestSession(ctx, sess.ID, now, sess.ExpiresAt, clearPrev)
		if touchErr != nil {
			return ResolveResult{}, touchErr
		}
		return ResolveResult{
			Session:      updated,
			CookieAction: CookieActionNone,
		}, nil
	}

	return ResolveResult{
		Session:      sess,
		CookieAction: CookieActionNone,
	}, nil
}

func (s *Service) rotate(ctx context.Context, sess Session, currentHash []byte, now time.Time) (ResolveResult, error) {
	newRaw, newHash, err := s.generateToken()
	if err != nil {
		return ResolveResult{}, err
	}

	updated, err := s.repo.RotateGuestSessionToken(
		ctx,
		sess.ID,
		currentHash,
		newHash[:],
		now,
		now.Add(s.cfg.RotateGrace),
		now.Add(s.cfg.SessionTTL),
	)
	if err == nil {
		return ResolveResult{
			Session:      updated,
			CookieAction: CookieActionSet,
			RawToken:     newRaw,
		}, nil
	}
	if !errors.Is(err, ErrSessionNotFound) {
		return ResolveResult{}, err
	}

	// Concurrent request won the rotation race: retry lookup via prev_token_hash within RotateGrace.
	retrySess, retryErr := s.repo.GetGuestSessionByTokenHash(ctx, currentHash, now)
	if retryErr != nil {
		return ResolveResult{}, retryErr
	}
	return ResolveResult{
		Session:      retrySess,
		CookieAction: CookieActionNone,
	}, nil
}

// PrepareCreate generates a new token and lifecycle timestamps without writing to storage.
func (s *Service) PrepareCreate() (PreparedSession, error) {
	rawToken, hash, err := s.generateToken()
	if err != nil {
		return PreparedSession{}, err
	}
	now := s.cfg.Now().UTC()
	return PreparedSession{
		RawToken:  rawToken,
		TokenHash: hash,
		Now:       now,
		ExpiresAt: now.Add(s.cfg.SessionTTL),
	}, nil
}

func (s *Service) Create(ctx context.Context) (ResolveResult, error) {
	prepared, err := s.PrepareCreate()
	if err != nil {
		return ResolveResult{}, err
	}

	sess, err := s.repo.CreateGuestSession(ctx, prepared.TokenHash[:], prepared.Now, prepared.ExpiresAt)
	if err != nil {
		return ResolveResult{}, err
	}
	return ResolveResult{
		Session:      sess,
		Created:      true,
		CookieAction: CookieActionSet,
		RawToken:     prepared.RawToken,
	}, nil
}

func (s *Service) CleanupExpired(ctx context.Context, retention time.Duration, batchLimit int32) (int64, error) {
	if retention < 0 {
		return 0, errors.New("guest cleanup retention must not be negative")
	}
	if batchLimit <= 0 {
		return 0, errors.New("guest cleanup batch limit must be positive")
	}
	cutoff := s.cfg.Now().UTC().Add(-retention)
	return s.repo.DeleteExpiredGuestSessions(ctx, cutoff, batchLimit)
}

func (s *Service) generateToken() (rawToken string, hash [32]byte, err error) {
	var raw [TokenBytes]byte
	if _, err = io.ReadFull(s.randReader, raw[:]); err != nil {
		return "", [32]byte{}, fmt.Errorf("generate guest session token: %w", err)
	}
	encoded := base64.RawURLEncoding.EncodeToString(raw[:])
	return encoded, HashToken(encoded), nil
}
