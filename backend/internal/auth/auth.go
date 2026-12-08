package auth

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

const (
	jwtAlgHS256 = "HS256"
	jwtTypJWT   = "JWT"
)

type Role string

const (
	RoleEditor Role = "editor"
	RoleAdmin  Role = "admin"
)

type User struct {
	ID          uuid.UUID
	AuthSubject string
	Role        Role
}

type Principal struct {
	UserID        uuid.UUID
	AuthSubject   string
	Role          Role
	IsStaticToken bool
}

var (
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrForbidden       = errors.New("forbidden")
	ErrUserNotFound    = errors.New("user not found")
)

type UserStore interface {
	GetUserByAuthSubject(ctx context.Context, authSubject string) (User, error)
}

type Config struct {
	StaticAdminToken string
	TokenSecret      string
	Users            UserStore
	Now              func() time.Time
}

type principalContextKey struct{}

func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	return context.WithValue(ctx, principalContextKey{}, principal)
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	if ctx == nil {
		return Principal{}, false
	}
	principal, ok := ctx.Value(principalContextKey{}).(Principal)
	return principal, ok
}

type Authenticator struct {
	staticEnabled bool
	staticDigest  [sha256.Size]byte
	tokenSecret   []byte
	users         UserStore
	now           func() time.Time
}

func NewAuthenticator(cfg Config) (*Authenticator, error) {
	if cfg.TokenSecret != "" && cfg.Users == nil {
		return nil, errors.New("auth user store is required when token secret is configured")
	}
	nowFn := cfg.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	authenticator := &Authenticator{
		staticEnabled: cfg.StaticAdminToken != "",
		users:         cfg.Users,
		now:           nowFn,
	}
	if authenticator.staticEnabled {
		authenticator.staticDigest = sha256.Sum256([]byte(cfg.StaticAdminToken))
	}
	if cfg.TokenSecret != "" {
		authenticator.tokenSecret = []byte(cfg.TokenSecret)
	}
	return authenticator, nil
}

func (a *Authenticator) Enabled() bool {
	return a != nil && (a.staticEnabled || len(a.tokenSecret) > 0)
}

func (a *Authenticator) Authenticate(ctx context.Context, token string, allowedRoles ...Role) (Principal, error) {
	if !a.Enabled() || token == "" {
		return Principal{}, ErrUnauthenticated
	}
	if a.matchesStaticToken(token) {
		if !slices.Contains(allowedRoles, RoleAdmin) {
			return Principal{}, ErrForbidden
		}
		return Principal{
			Role:          RoleAdmin,
			IsStaticToken: true,
		}, nil
	}
	if len(a.tokenSecret) == 0 {
		return Principal{}, ErrUnauthenticated
	}

	subject, err := a.verifyHS256(token)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}

	user, err := a.users.GetUserByAuthSubject(ctx, subject)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return Principal{}, ErrForbidden
		}
		return Principal{}, err
	}
	if !slices.Contains(allowedRoles, user.Role) {
		return Principal{}, ErrForbidden
	}

	return Principal{
		UserID:      user.ID,
		AuthSubject: user.AuthSubject,
		Role:        user.Role,
	}, nil
}

func (a *Authenticator) matchesStaticToken(token string) bool {
	if !a.staticEnabled {
		return false
	}
	digest := sha256.Sum256([]byte(token))
	return subtle.ConstantTimeCompare(a.staticDigest[:], digest[:]) == 1
}

type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

type jwtSignClaims struct {
	Sub string `json:"sub"`
	Exp int64  `json:"exp"`
}

func SignHS256Token(secret, subject string, expiresAt time.Time) (string, error) {
	if secret == "" {
		return "", errors.New("auth token secret must not be empty")
	}
	if !validSubject(subject) {
		return "", errors.New("auth token subject must be non-empty without surrounding whitespace")
	}
	if expiresAt.IsZero() {
		return "", errors.New("auth token expiration must not be zero")
	}

	headerJSON, err := json.Marshal(jwtHeader{
		Alg: jwtAlgHS256,
		Typ: jwtTypJWT,
	})
	if err != nil {
		return "", fmt.Errorf("encode jwt header: %w", err)
	}
	payloadJSON, err := json.Marshal(jwtSignClaims{
		Sub: subject,
		Exp: expiresAt.Unix(),
	})
	if err != nil {
		return "", fmt.Errorf("encode jwt payload: %w", err)
	}

	signingInput := base64.RawURLEncoding.EncodeToString(headerJSON) + "." +
		base64.RawURLEncoding.EncodeToString(payloadJSON)
	signature := computeHS256([]byte(secret), signingInput)
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(signature), nil
}

func (a *Authenticator) verifyHS256(token string) (string, error) {
	headerSeg, payloadSeg, sigSeg, ok := splitJWTSegments(token)
	if !ok {
		return "", ErrUnauthenticated
	}

	sig, err := decodeBase64URLStrict(sigSeg)
	if err != nil {
		return "", ErrUnauthenticated
	}
	signingInput := token[:len(headerSeg)+1+len(payloadSeg)]
	if !hmac.Equal(computeHS256(a.tokenSecret, signingInput), sig) {
		return "", ErrUnauthenticated
	}

	headerBytes, err := decodeBase64URLStrict(headerSeg)
	if err != nil {
		return "", ErrUnauthenticated
	}
	if err = validateJWTHeader(headerBytes); err != nil {
		return "", ErrUnauthenticated
	}

	payloadBytes, err := decodeBase64URLStrict(payloadSeg)
	if err != nil {
		return "", ErrUnauthenticated
	}
	return validateJWTClaims(payloadBytes, a.now())
}

func splitJWTSegments(token string) (headerSeg, payloadSeg, sigSeg string, ok bool) {
	headerSeg, rest, found := strings.Cut(token, ".")
	if !found {
		return "", "", "", false
	}
	payloadSeg, sigSeg, found = strings.Cut(rest, ".")
	if !found || strings.ContainsRune(sigSeg, '.') {
		return "", "", "", false
	}
	if !isStrictBase64URLSegment(headerSeg) || !isStrictBase64URLSegment(payloadSeg) || !isStrictBase64URLSegment(sigSeg) {
		return "", "", "", false
	}
	return headerSeg, payloadSeg, sigSeg, true
}

func isStrictBase64URLSegment(segment string) bool {
	if segment == "" {
		return false
	}
	for i := range len(segment) {
		b := segment[i]
		isUpper := b >= 'A' && b <= 'Z'
		isLower := b >= 'a' && b <= 'z'
		isDigit := b >= '0' && b <= '9'
		isURLSpecial := b == '-' || b == '_'
		if !isUpper && !isLower && !isDigit && !isURLSpecial {
			return false
		}
	}
	return true
}

func decodeBase64URLStrict(segment string) ([]byte, error) {
	return base64.RawURLEncoding.Strict().DecodeString(segment)
}

func computeHS256(secret []byte, signingInput string) []byte {
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write([]byte(signingInput))
	return mac.Sum(nil)
}

func validateJWTHeader(data []byte) error {
	fields, err := parseJSONObject(data)
	if err != nil {
		return ErrUnauthenticated
	}
	algRaw, hasAlg := fields["alg"]
	if !hasAlg {
		return ErrUnauthenticated
	}
	alg, algOK := decodeStrictJSONString(algRaw)
	if !algOK || alg != jwtAlgHS256 {
		return ErrUnauthenticated
	}
	if typRaw, hasTyp := fields["typ"]; hasTyp {
		typ, typOK := decodeStrictJSONString(typRaw)
		if !typOK || typ != jwtTypJWT {
			return ErrUnauthenticated
		}
	}
	if _, hasCrit := fields["crit"]; hasCrit {
		return ErrUnauthenticated
	}
	return nil
}

func validateJWTClaims(data []byte, now time.Time) (string, error) {
	fields, err := parseJSONObject(data)
	if err != nil {
		return "", ErrUnauthenticated
	}
	subject, err := validateSubjectClaim(fields)
	if err != nil {
		return "", ErrUnauthenticated
	}
	if err = validateTimeClaims(fields, now); err != nil {
		return "", ErrUnauthenticated
	}
	return subject, nil
}

func validateSubjectClaim(fields map[string]json.RawMessage) (string, error) {
	subRaw, hasSub := fields["sub"]
	if !hasSub {
		return "", ErrUnauthenticated
	}
	subject, subOK := decodeStrictJSONString(subRaw)
	if !subOK || !validSubject(subject) {
		return "", ErrUnauthenticated
	}
	return subject, nil
}

func validateTimeClaims(fields map[string]json.RawMessage, now time.Time) error {
	expRaw, hasExp := fields["exp"]
	if !hasExp {
		return ErrUnauthenticated
	}
	exp, expOK := decodeNumericClaim(expRaw)
	if !expOK || !exp.after(now) {
		return ErrUnauthenticated
	}
	if nbfRaw, hasNbf := fields["nbf"]; hasNbf {
		nbf, nbfOK := decodeNumericClaim(nbfRaw)
		if !nbfOK || !nbf.notAfter(now) {
			return ErrUnauthenticated
		}
	}
	if iatRaw, hasIat := fields["iat"]; hasIat {
		if _, iatOK := decodeNumericClaim(iatRaw); !iatOK {
			return ErrUnauthenticated
		}
	}
	return nil
}

func validSubject(subject string) bool {
	if subject == "" || strings.TrimSpace(subject) != subject {
		return false
	}
	if strings.IndexByte(subject, 0) >= 0 || !utf8.ValidString(subject) {
		return false
	}
	return true
}

func parseJSONObject(data []byte) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	if err := expectJSONDelim(dec, '{'); err != nil {
		return nil, err
	}

	fields := map[string]json.RawMessage{}
	for dec.More() {
		key, raw, err := readJSONField(dec)
		if err != nil {
			return nil, err
		}
		if _, exists := fields[key]; exists {
			return nil, errors.New("duplicate json object key")
		}
		fields[key] = raw
	}

	if err := expectJSONDelim(dec, '}'); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("unexpected trailing json data")
	}
	return fields, nil
}

func expectJSONDelim(dec *json.Decoder, want json.Delim) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := tok.(json.Delim)
	if !ok || delim != want {
		return errors.New("unexpected json token")
	}
	return nil
}

func readJSONField(dec *json.Decoder) (key string, raw json.RawMessage, err error) {
	keyTok, err := dec.Token()
	if err != nil {
		return "", nil, err
	}
	key, ok := keyTok.(string)
	if !ok {
		return "", nil, errors.New("expected json object key")
	}
	err = dec.Decode(&raw)
	if err != nil {
		return "", nil, err
	}
	return key, raw, nil
}

func decodeStrictJSONString(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' || !utf8.Valid(trimmed) {
		return "", false
	}
	var value string
	if err := json.Unmarshal(trimmed, &value); err != nil {
		return "", false
	}
	return value, true
}

type numericClaim struct {
	intVal   int64
	isInt    bool
	floatVal float64
}

func decodeNumericClaim(raw json.RawMessage) (numericClaim, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	tok, err := dec.Token()
	if err != nil {
		return numericClaim{}, false
	}
	num, ok := tok.(json.Number)
	if !ok {
		return numericClaim{}, false
	}
	if _, err = dec.Token(); !errors.Is(err, io.EOF) {
		return numericClaim{}, false
	}

	text := num.String()
	if intVal, parseErr := strconv.ParseInt(text, 10, 64); parseErr == nil {
		return numericClaim{
			intVal:   intVal,
			isInt:    true,
			floatVal: float64(intVal),
		}, true
	}
	floatVal, parseErr := strconv.ParseFloat(text, 64)
	if parseErr != nil || math.IsNaN(floatVal) || math.IsInf(floatVal, 0) {
		return numericClaim{}, false
	}
	return numericClaim{floatVal: floatVal}, true
}

func (n numericClaim) after(t time.Time) bool {
	if n.isInt {
		return n.intVal > t.Unix()
	}
	return n.floatVal > float64(t.Unix())+float64(t.Nanosecond())/1e9
}

func (n numericClaim) notAfter(t time.Time) bool {
	if n.isInt {
		return n.intVal <= t.Unix()
	}
	return n.floatVal <= float64(t.Unix())+float64(t.Nanosecond())/1e9
}
