package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	testStaticAdminCredential = "synthetic-static-admin-credential-0123456789"
	testJWTSigningKey         = "synthetic-jwt-signing-key-at-least-32-bytes"
	testOtherJWTSigningKey    = "different-jwt-signing-key-at-least-32-bytes"
)

var (
	testAdminUserID  = uuid.MustParse("11111111-1111-4111-8111-111111111111")
	testEditorUserID = uuid.MustParse("22222222-2222-4222-8222-222222222222")
	testFixedNow     = time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
)

type stubUserStore struct {
	lookup func(ctx context.Context, authSubject string) (User, error)
	calls  atomic.Int32
}

func (s *stubUserStore) GetUserByAuthSubject(ctx context.Context, authSubject string) (User, error) {
	s.calls.Add(1)
	if s.lookup == nil {
		return User{}, ErrUserNotFound
	}
	return s.lookup(ctx, authSubject)
}

func newDefaultUserStore() *stubUserStore {
	return &stubUserStore{
		lookup: func(_ context.Context, authSubject string) (User, error) {
			switch authSubject {
			case "admin-subject":
				return User{
					ID:          testAdminUserID,
					AuthSubject: "admin-subject",
					Role:        RoleAdmin,
				}, nil
			case "editor-subject":
				return User{
					ID:          testEditorUserID,
					AuthSubject: "editor-subject",
					Role:        RoleEditor,
				}, nil
			default:
				return User{}, ErrUserNotFound
			}
		},
	}
}

func TestPrincipalContext(t *testing.T) {
	t.Parallel()

	t.Run("missing from empty context", func(t *testing.T) {
		t.Parallel()
		got, ok := PrincipalFromContext(t.Context())
		assert.False(t, ok)
		assert.Zero(t, got)
	})

	t.Run("nil context", func(t *testing.T) {
		t.Parallel()
		//nolint:staticcheck // Intentionally verifying nil-context defensive guard.
		got, ok := PrincipalFromContext(nil)
		assert.False(t, ok)
		assert.Zero(t, got)
	})

	t.Run("round trip principal", func(t *testing.T) {
		t.Parallel()
		want := Principal{
			UserID:      testAdminUserID,
			AuthSubject: "admin-subject",
			Role:        RoleAdmin,
		}
		ctx := WithPrincipal(t.Context(), want)
		got, ok := PrincipalFromContext(ctx)
		assert.True(t, ok)
		assert.Equal(t, want, got)
	})

	t.Run("isolated from unrelated context key", func(t *testing.T) {
		t.Parallel()
		type otherKey struct{}
		ctx := context.WithValue(t.Context(), otherKey{}, Principal{Role: RoleAdmin})
		got, ok := PrincipalFromContext(ctx)
		assert.False(t, ok)
		assert.Zero(t, got)
	})
}

func TestNewAuthenticator(t *testing.T) {
	t.Parallel()

	t.Run("rejects token secret without user store", func(t *testing.T) {
		t.Parallel()
		authenticator, err := NewAuthenticator(Config{
			TokenSecret: testJWTSigningKey,
		})
		require.Error(t, err)
		assert.Nil(t, authenticator)
		assert.NotContains(t, err.Error(), testJWTSigningKey)
	})

	t.Run("disabled when neither credential configured", func(t *testing.T) {
		t.Parallel()
		authenticator, err := NewAuthenticator(Config{})
		require.NoError(t, err)
		assert.False(t, authenticator.Enabled())
	})

	t.Run("enabled with static admin token only", func(t *testing.T) {
		t.Parallel()
		authenticator, err := NewAuthenticator(Config{
			StaticAdminToken: testStaticAdminCredential,
		})
		require.NoError(t, err)
		assert.True(t, authenticator.Enabled())
	})

	t.Run("enabled with jwt secret and user store", func(t *testing.T) {
		t.Parallel()
		authenticator, err := NewAuthenticator(Config{
			TokenSecret: testJWTSigningKey,
			Users:       newDefaultUserStore(),
		})
		require.NoError(t, err)
		assert.True(t, authenticator.Enabled())
	})

	t.Run("nil and zero value fail closed", func(t *testing.T) {
		t.Parallel()
		var nilAuth *Authenticator
		assert.False(t, nilAuth.Enabled())
		_, err := nilAuth.Authenticate(t.Context(), testStaticAdminCredential, RoleAdmin)
		require.ErrorIs(t, err, ErrUnauthenticated)

		zeroAuth := &Authenticator{}
		assert.False(t, zeroAuth.Enabled())
		_, err = zeroAuth.Authenticate(t.Context(), testStaticAdminCredential, RoleAdmin)
		require.ErrorIs(t, err, ErrUnauthenticated)
	})
}

func TestAuthenticator_DisabledFailClosed(t *testing.T) {
	t.Parallel()

	validJWT, err := SignHS256Token(testJWTSigningKey, "admin-subject", testFixedNow.Add(time.Hour))
	require.NoError(t, err)

	for _, tc := range []struct {
		name  string
		token string
	}{
		{name: "empty token", token: ""},
		{name: "static-like token", token: testStaticAdminCredential},
		{name: "signed jwt", token: validJWT},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store := newDefaultUserStore()
			authenticator, cfgErr := NewAuthenticator(Config{
				Users: store,
				Now:   fixedClock(testFixedNow),
			})
			require.NoError(t, cfgErr)
			assert.False(t, authenticator.Enabled())

			principal, authErr := authenticator.Authenticate(t.Context(), tc.token, RoleEditor, RoleAdmin)
			require.ErrorIs(t, authErr, ErrUnauthenticated)
			assert.Zero(t, principal)
			assert.Zero(t, store.calls.Load())
		})
	}
}

func TestAuthenticator_StaticToken(t *testing.T) {
	t.Parallel()

	t.Run("static token only", func(t *testing.T) {
		t.Parallel()
		authenticator, err := NewAuthenticator(Config{
			StaticAdminToken: testStaticAdminCredential,
			Now:              fixedClock(testFixedNow),
		})
		require.NoError(t, err)

		for _, tc := range []struct {
			name          string
			token         string
			allowedRoles  []Role
			wantErr       error
			wantPrincipal Principal
		}{
			{
				name:          "matches admin role",
				token:         testStaticAdminCredential,
				allowedRoles:  []Role{RoleAdmin},
				wantPrincipal: Principal{Role: RoleAdmin, IsStaticToken: true},
			},
			{
				name:          "matches staff roles",
				token:         testStaticAdminCredential,
				allowedRoles:  []Role{RoleEditor, RoleAdmin},
				wantPrincipal: Principal{Role: RoleAdmin, IsStaticToken: true},
			},
			{
				name:         "forbidden when admin not allowed",
				token:        testStaticAdminCredential,
				allowedRoles: []Role{RoleEditor},
				wantErr:      ErrForbidden,
			},
			{
				name:         "forbidden when allowed roles empty",
				token:        testStaticAdminCredential,
				allowedRoles: nil,
				wantErr:      ErrForbidden,
			},
			{
				name:         "wrong token rejected",
				token:        testStaticAdminCredential + "-wrong",
				allowedRoles: []Role{RoleAdmin},
				wantErr:      ErrUnauthenticated,
			},
			{
				name:         "empty token rejected",
				token:        "",
				allowedRoles: []Role{RoleAdmin},
				wantErr:      ErrUnauthenticated,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				got, authErr := authenticator.Authenticate(t.Context(), tc.token, tc.allowedRoles...)
				if tc.wantErr != nil {
					require.ErrorIs(t, authErr, tc.wantErr)
					assert.Zero(t, got)
					return
				}
				require.NoError(t, authErr)
				assert.Equal(t, tc.wantPrincipal, got)
			})
		}
	})

	t.Run("static token with jwt fallback", func(t *testing.T) {
		t.Parallel()
		adminJWT, err := SignHS256Token(testJWTSigningKey, "admin-subject", testFixedNow.Add(time.Hour))
		require.NoError(t, err)
		editorJWT, err := SignHS256Token(testJWTSigningKey, "editor-subject", testFixedNow.Add(time.Hour))
		require.NoError(t, err)

		for _, tc := range []struct {
			name          string
			token         string
			allowedRoles  []Role
			wantErr       error
			wantPrincipal Principal
			wantDBCalls   int32
		}{
			{
				name:          "static token short-circuits without db lookup",
				token:         testStaticAdminCredential,
				allowedRoles:  []Role{RoleAdmin},
				wantPrincipal: Principal{Role: RoleAdmin, IsStaticToken: true},
				wantDBCalls:   0,
			},
			{
				name:         "non-matching static falls back to admin jwt",
				token:        adminJWT,
				allowedRoles: []Role{RoleAdmin},
				wantPrincipal: Principal{
					UserID:      testAdminUserID,
					AuthSubject: "admin-subject",
					Role:        RoleAdmin,
				},
				wantDBCalls: 1,
			},
			{
				name:         "non-matching static falls back to editor jwt on staff route",
				token:        editorJWT,
				allowedRoles: []Role{RoleEditor, RoleAdmin},
				wantPrincipal: Principal{
					UserID:      testEditorUserID,
					AuthSubject: "editor-subject",
					Role:        RoleEditor,
				},
				wantDBCalls: 1,
			},
			{
				name:         "non-matching static falls back to editor jwt forbidden on admin route",
				token:        editorJWT,
				allowedRoles: []Role{RoleAdmin},
				wantErr:      ErrForbidden,
				wantDBCalls:  1,
			},
			{
				name:         "wrong non-jwt token fails unauthenticated without db lookup",
				token:        "not-the-static-token-and-not-a-jwt",
				allowedRoles: []Role{RoleAdmin},
				wantErr:      ErrUnauthenticated,
				wantDBCalls:  0,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				t.Parallel()
				store := newDefaultUserStore()
				authenticator, cfgErr := NewAuthenticator(Config{
					StaticAdminToken: testStaticAdminCredential,
					TokenSecret:      testJWTSigningKey,
					Users:            store,
					Now:              fixedClock(testFixedNow),
				})
				require.NoError(t, cfgErr)

				got, authErr := authenticator.Authenticate(t.Context(), tc.token, tc.allowedRoles...)
				if tc.wantErr != nil {
					require.ErrorIs(t, authErr, tc.wantErr)
					assert.Zero(t, got)
				} else {
					require.NoError(t, authErr)
					assert.Equal(t, tc.wantPrincipal, got)
				}
				assert.Equal(t, tc.wantDBCalls, store.calls.Load())
			})
		}
	})
}

func TestAuthenticator_JWT_RBAC(t *testing.T) {
	t.Parallel()

	adminToken, err := SignHS256Token(testJWTSigningKey, "admin-subject", testFixedNow.Add(time.Hour))
	require.NoError(t, err)
	editorToken, err := SignHS256Token(testJWTSigningKey, "editor-subject", testFixedNow.Add(time.Hour))
	require.NoError(t, err)
	unknownUserToken, err := SignHS256Token(testJWTSigningKey, "missing-subject", testFixedNow.Add(time.Hour))
	require.NoError(t, err)
	headerWithoutTyp := makeRawHS256JWT(
		testJWTSigningKey,
		`{"alg":"HS256"}`,
		fmt.Sprintf(`{"sub":"admin-subject","exp":%d}`, testFixedNow.Add(time.Second).Unix()),
	)
	exactBoundaryClaims := makeRawHS256JWT(
		testJWTSigningKey,
		`{"alg":"HS256","typ":"JWT"}`,
		fmt.Sprintf(
			`{"sub":"admin-subject","exp":%d,"nbf":%d,"iat":%d}`,
			testFixedNow.Add(time.Second).Unix(),
			testFixedNow.Unix(),
			testFixedNow.Unix(),
		),
	)
	fractionalClaims := makeRawHS256JWT(
		testJWTSigningKey,
		`{"alg":"HS256","typ":"JWT"}`,
		fmt.Sprintf(
			`{"sub":"editor-subject","exp":%d.5,"nbf":%d.0,"iat":%d.25}`,
			testFixedNow.Unix(),
			testFixedNow.Unix(),
			testFixedNow.Add(-time.Minute).Unix(),
		),
	)

	for _, tc := range []struct {
		name          string
		token         string
		allowedRoles  []Role
		wantErr       error
		wantPrincipal Principal
	}{
		{
			name:         "admin on admin route",
			token:        adminToken,
			allowedRoles: []Role{RoleAdmin},
			wantPrincipal: Principal{
				UserID:      testAdminUserID,
				AuthSubject: "admin-subject",
				Role:        RoleAdmin,
			},
		},
		{
			name:         "admin on staff route",
			token:        adminToken,
			allowedRoles: []Role{RoleEditor, RoleAdmin},
			wantPrincipal: Principal{
				UserID:      testAdminUserID,
				AuthSubject: "admin-subject",
				Role:        RoleAdmin,
			},
		},
		{
			name:         "editor on staff route",
			token:        editorToken,
			allowedRoles: []Role{RoleEditor, RoleAdmin},
			wantPrincipal: Principal{
				UserID:      testEditorUserID,
				AuthSubject: "editor-subject",
				Role:        RoleEditor,
			},
		},
		{
			name:         "editor forbidden on admin route",
			token:        editorToken,
			allowedRoles: []Role{RoleAdmin},
			wantErr:      ErrForbidden,
		},
		{
			name:         "unknown subject forbidden",
			token:        unknownUserToken,
			allowedRoles: []Role{RoleEditor, RoleAdmin},
			wantErr:      ErrForbidden,
		},
		{
			name:         "empty allowed roles forbidden",
			token:        adminToken,
			allowedRoles: nil,
			wantErr:      ErrForbidden,
		},
		{
			name:         "header without typ accepted",
			token:        headerWithoutTyp,
			allowedRoles: []Role{RoleAdmin},
			wantPrincipal: Principal{
				UserID:      testAdminUserID,
				AuthSubject: "admin-subject",
				Role:        RoleAdmin,
			},
		},
		{
			name:         "exact exp and nbf boundaries accepted",
			token:        exactBoundaryClaims,
			allowedRoles: []Role{RoleAdmin},
			wantPrincipal: Principal{
				UserID:      testAdminUserID,
				AuthSubject: "admin-subject",
				Role:        RoleAdmin,
			},
		},
		{
			name:         "fractional numeric claims accepted",
			token:        fractionalClaims,
			allowedRoles: []Role{RoleEditor, RoleAdmin},
			wantPrincipal: Principal{
				UserID:      testEditorUserID,
				AuthSubject: "editor-subject",
				Role:        RoleEditor,
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store := newDefaultUserStore()
			authenticator, cfgErr := NewAuthenticator(Config{
				TokenSecret: testJWTSigningKey,
				Users:       store,
				Now:         fixedClock(testFixedNow),
			})
			require.NoError(t, cfgErr)

			got, authErr := authenticator.Authenticate(t.Context(), tc.token, tc.allowedRoles...)
			if tc.wantErr != nil {
				require.ErrorIs(t, authErr, tc.wantErr)
				assert.Zero(t, got)
			} else {
				require.NoError(t, authErr)
				assert.Equal(t, tc.wantPrincipal, got)
			}
			assert.Equal(t, int32(1), store.calls.Load())
		})
	}

	t.Run("wrapped ErrUserNotFound maps to ErrForbidden", func(t *testing.T) {
		t.Parallel()
		store := &stubUserStore{
			lookup: func(context.Context, string) (User, error) {
				return User{}, fmt.Errorf("lookup user: %w", ErrUserNotFound)
			},
		}
		authenticator, cfgErr := NewAuthenticator(Config{
			TokenSecret: testJWTSigningKey,
			Users:       store,
			Now:         fixedClock(testFixedNow),
		})
		require.NoError(t, cfgErr)

		_, authErr := authenticator.Authenticate(t.Context(), adminToken, RoleAdmin)
		require.ErrorIs(t, authErr, ErrForbidden)
	})

	t.Run("role change takes effect immediately on next request", func(t *testing.T) {
		t.Parallel()
		role := RoleEditor
		store := &stubUserStore{
			lookup: func(_ context.Context, authSubject string) (User, error) {
				return User{
					ID:          testEditorUserID,
					AuthSubject: authSubject,
					Role:        role,
				}, nil
			},
		}
		authenticator, cfgErr := NewAuthenticator(Config{
			TokenSecret: testJWTSigningKey,
			Users:       store,
			Now:         fixedClock(testFixedNow),
		})
		require.NoError(t, cfgErr)

		_, authErr := authenticator.Authenticate(t.Context(), editorToken, RoleAdmin)
		require.ErrorIs(t, authErr, ErrForbidden)

		role = RoleAdmin
		principal, authErr := authenticator.Authenticate(t.Context(), editorToken, RoleAdmin)
		require.NoError(t, authErr)
		assert.Equal(t, RoleAdmin, principal.Role)
		assert.Equal(t, int32(2), store.calls.Load())
	})

	t.Run("default clock validates live future token", func(t *testing.T) {
		t.Parallel()
		liveToken, signErr := SignHS256Token(testJWTSigningKey, "admin-subject", time.Now().Add(time.Hour))
		require.NoError(t, signErr)

		authenticator, cfgErr := NewAuthenticator(Config{
			TokenSecret: testJWTSigningKey,
			Users:       newDefaultUserStore(),
		})
		require.NoError(t, cfgErr)

		principal, authErr := authenticator.Authenticate(t.Context(), liveToken, RoleAdmin)
		require.NoError(t, authErr)
		assert.Equal(t, RoleAdmin, principal.Role)
	})
}

func TestAuthenticator_JWT_InvalidTokens(t *testing.T) {
	t.Parallel()

	futureExp := strconv.FormatInt(testFixedNow.Add(time.Hour).Unix(), 10)
	nowUnix := strconv.FormatInt(testFixedNow.Unix(), 10)
	pastUnix := strconv.FormatInt(testFixedNow.Add(-time.Second).Unix(), 10)
	futureNbf := strconv.FormatInt(testFixedNow.Add(time.Second).Unix(), 10)

	validToken, err := SignHS256Token(testJWTSigningKey, "admin-subject", testFixedNow.Add(time.Hour))
	require.NoError(t, err)
	parts := strings.Split(validToken, ".")
	require.Len(t, parts, 3)

	tamperedPayload := base64.RawURLEncoding.EncodeToString(
		[]byte(fmt.Sprintf(`{"sub":"editor-subject","exp":%s}`, futureExp)),
	)
	tamperedHeader := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256"}`))
	wrongKeyToken := makeRawHS256JWT(
		testOtherJWTSigningKey,
		`{"alg":"HS256","typ":"JWT"}`,
		fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp),
	)

	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	sigBytes[0] ^= 0x01
	flippedSig := base64.RawURLEncoding.EncodeToString(sigBytes)

	nonCanonicalHeaderSeg := makeNonCanonicalBase64URL(t, []byte(`{"alg":"HS256"} `))
	nonCanonicalPayloadSeg := makeNonCanonicalBase64URL(t, []byte(fmt.Sprintf(`{"sub":"admin-subject","exp":%s} `, futureExp)))
	nonCanonicalSigSeg := makeNonCanonicalBase64URL(t, computeHS256([]byte(testJWTSigningKey), parts[0]+"."+parts[1]))

	tests := []struct {
		name  string
		now   time.Time
		token string
	}{
		{name: "empty token", token: ""},
		{name: "single segment", token: "onlyone"},
		{name: "two segments", token: parts[0] + "." + parts[1]},
		{name: "four segments", token: validToken + ".extra"},
		{name: "empty header segment", token: "." + parts[1] + "." + parts[2]},
		{name: "empty payload segment", token: parts[0] + ".." + parts[2]},
		{name: "empty signature segment", token: parts[0] + "." + parts[1] + "."},
		{name: "cr in header", token: parts[0][:4] + "\r" + parts[0][4:] + "." + parts[1] + "." + parts[2]},
		{name: "lf in header", token: parts[0][:4] + "\n" + parts[0][4:] + "." + parts[1] + "." + parts[2]},
		{name: "crlf in payload", token: parts[0] + "." + parts[1][:4] + "\r\n" + parts[1][4:] + "." + parts[2]},
		{name: "lf in signature", token: parts[0] + "." + parts[1] + "." + parts[2][:4] + "\n" + parts[2][4:]},
		{name: "base64 padding in header", token: parts[0] + "=." + parts[1] + "." + parts[2]},
		{name: "base64 padding in signature", token: parts[0] + "." + parts[1] + "." + parts[2] + "="},
		{name: "standard base64 plus char", token: parts[0] + "." + parts[1] + "." + "a+b"},
		{name: "standard base64 slash char", token: parts[0] + "." + parts[1] + "." + "a/b"},
		{name: "whitespace in segment", token: parts[0] + "." + parts[1] + ". " + parts[2]},
		{name: "non-canonical base64url header", token: signRawSegments(testJWTSigningKey, nonCanonicalHeaderSeg, parts[1])},
		{name: "non-canonical base64url payload", token: signRawSegments(testJWTSigningKey, parts[0], nonCanonicalPayloadSeg)},
		{name: "non-canonical base64url signature", token: parts[0] + "." + parts[1] + "." + nonCanonicalSigSeg},
		{name: "wrong signing secret", token: wrongKeyToken},
		{name: "tampered payload", token: parts[0] + "." + tamperedPayload + "." + parts[2]},
		{name: "tampered header", token: tamperedHeader + "." + parts[1] + "." + parts[2]},
		{name: "tampered signature", token: parts[0] + "." + parts[1] + "." + flippedSig},
		{
			name:  "alg none unsigned",
			token: base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + parts[1] + ".sig",
		},
		{
			name:  "alg none signed with hmac secret",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"none","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "alg RS256 signed with hmac secret",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"RS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "alg lowercase hs256",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"hs256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "header missing alg",
			token: makeRawHS256JWT(testJWTSigningKey, `{"typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "header uppercase ALG key",
			token: makeRawHS256JWT(testJWTSigningKey, `{"ALG":"HS256"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "header alg null",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":null}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "header typ null",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":null}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "header typ empty string",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":""}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "header typ wrong value",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWE"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "header crit unsupported",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","crit":["exp"]}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "header duplicate key",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","alg":"none"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "header not json object",
			token: makeRawHS256JWT(testJWTSigningKey, `["HS256"]`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "header trailing json",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256"}{}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "payload not json object",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256"}`, `null`),
		},
		{
			name:  "payload trailing json",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}{}`, futureExp)),
		},
		{
			name:  "payload duplicate exp key",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":1,"exp":%s}`, futureExp)),
		},
		{
			name:  "missing exp",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, `{"sub":"admin-subject"}`),
		},
		{
			name:  "exp null",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, `{"sub":"admin-subject","exp":null}`),
		},
		{
			name:  "exp string",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%q}`, futureExp)),
		},
		{
			name:  "exp bool",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, `{"sub":"admin-subject","exp":true}`),
		},
		{
			name:  "exp non-finite positive overflow",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, `{"sub":"admin-subject","exp":1e309}`),
		},
		{
			name:  "exp non-finite negative overflow",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, `{"sub":"admin-subject","exp":-1e309}`),
		},
		{
			name:  "exp invalid json NaN literal",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, `{"sub":"admin-subject","exp":NaN}`),
		},
		{
			name:  "exp equal to now rejected",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, nowUnix)),
		},
		{
			name:  "exp in the past",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, pastUnix)),
		},
		{
			name:  "exp equal to sub-second now rejected",
			now:   testFixedNow.Add(time.Nanosecond),
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s}`, nowUnix)),
		},
		{
			name:  "nbf null",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s,"nbf":null}`, futureExp)),
		},
		{
			name:  "nbf string",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s,"nbf":%q}`, futureExp, nowUnix)),
		},
		{
			name:  "nbf bool",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s,"nbf":false}`, futureExp)),
		},
		{
			name:  "nbf non-finite overflow",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s,"nbf":1e309}`, futureExp)),
		},
		{
			name:  "nbf in the future",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s,"nbf":%s}`, futureExp, futureNbf)),
		},
		{
			name:  "nbf fractional future",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s,"nbf":%s.5}`, futureExp, nowUnix)),
		},
		{
			name:  "iat null",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s,"iat":null}`, futureExp)),
		},
		{
			name:  "iat string",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s,"iat":%q}`, futureExp, nowUnix)),
		},
		{
			name:  "iat bool",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s,"iat":true}`, futureExp)),
		},
		{
			name:  "iat non-finite overflow",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject","exp":%s,"iat":1e309}`, futureExp)),
		},
		{
			name:  "missing sub",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"exp":%s}`, futureExp)),
		},
		{
			name:  "sub null",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":null,"exp":%s}`, futureExp)),
		},
		{
			name:  "sub non-string",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":123,"exp":%s}`, futureExp)),
		},
		{
			name:  "sub empty",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"","exp":%s}`, futureExp)),
		},
		{
			name:  "sub whitespace only",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"   ","exp":%s}`, futureExp)),
		},
		{
			name:  "sub leading space",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":" admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "sub trailing space",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject ","exp":%s}`, futureExp)),
		},
		{
			name:  "sub leading tab",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"\tadmin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "sub trailing newline",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin-subject\n","exp":%s}`, futureExp)),
		},
		{
			name:  "sub leading nbsp",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"\u00a0admin-subject","exp":%s}`, futureExp)),
		},
		{
			name:  "sub nul byte",
			token: makeRawHS256JWT(testJWTSigningKey, `{"alg":"HS256","typ":"JWT"}`, fmt.Sprintf(`{"sub":"admin\u0000subject","exp":%s}`, futureExp)),
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clock := testFixedNow
			if !tc.now.IsZero() {
				clock = tc.now
			}
			store := newDefaultUserStore()
			authenticator, cfgErr := NewAuthenticator(Config{
				TokenSecret: testJWTSigningKey,
				Users:       store,
				Now:         fixedClock(clock),
			})
			require.NoError(t, cfgErr)

			principal, authErr := authenticator.Authenticate(t.Context(), tc.token, RoleEditor, RoleAdmin)
			require.ErrorIs(t, authErr, ErrUnauthenticated)
			assert.Zero(t, principal)
			assert.Zero(t, store.calls.Load())
		})
	}
}

func TestAuthenticator_UserStoreErrorPropagates(t *testing.T) {
	t.Parallel()

	token, err := SignHS256Token(testJWTSigningKey, "admin-subject", testFixedNow.Add(time.Hour))
	require.NoError(t, err)

	dbFailure := errors.New("database connection lost")
	for _, tc := range []struct {
		name     string
		storeErr error
	}{
		{name: "database error", storeErr: dbFailure},
		{name: "context canceled", storeErr: context.Canceled},
		{name: "context deadline exceeded", storeErr: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store := &stubUserStore{
				lookup: func(context.Context, string) (User, error) {
					return User{}, tc.storeErr
				},
			}
			authenticator, cfgErr := NewAuthenticator(Config{
				TokenSecret: testJWTSigningKey,
				Users:       store,
				Now:         fixedClock(testFixedNow),
			})
			require.NoError(t, cfgErr)

			principal, authErr := authenticator.Authenticate(t.Context(), token, RoleAdmin)
			require.ErrorIs(t, authErr, tc.storeErr)
			require.NotErrorIs(t, authErr, ErrUnauthenticated)
			require.NotErrorIs(t, authErr, ErrForbidden)
			assert.Equal(t, tc.storeErr, authErr)
			assert.Zero(t, principal)
		})
	}
}

func TestSignHS256Token(t *testing.T) {
	t.Parallel()

	t.Run("produces verifiable hs256 token", func(t *testing.T) {
		t.Parallel()
		token, err := SignHS256Token(testJWTSigningKey, "admin-subject", testFixedNow.Add(time.Minute))
		require.NoError(t, err)
		assert.Len(t, strings.Split(token, "."), 3)

		authenticator, err := NewAuthenticator(Config{
			TokenSecret: testJWTSigningKey,
			Users:       newDefaultUserStore(),
			Now:         fixedClock(testFixedNow),
		})
		require.NoError(t, err)

		principal, err := authenticator.Authenticate(t.Context(), token, RoleAdmin)
		require.NoError(t, err)
		assert.Equal(t, Principal{
			UserID:      testAdminUserID,
			AuthSubject: "admin-subject",
			Role:        RoleAdmin,
		}, principal)
	})

	for _, tc := range []struct {
		name      string
		secret    string
		subject   string
		expiresAt time.Time
	}{
		{name: "empty secret", secret: "", subject: "admin-subject", expiresAt: testFixedNow.Add(time.Minute)},
		{name: "empty subject", secret: testJWTSigningKey, subject: "", expiresAt: testFixedNow.Add(time.Minute)},
		{name: "leading space subject", secret: testJWTSigningKey, subject: " admin-subject", expiresAt: testFixedNow.Add(time.Minute)},
		{name: "trailing space subject", secret: testJWTSigningKey, subject: "admin-subject ", expiresAt: testFixedNow.Add(time.Minute)},
		{name: "nul byte subject", secret: testJWTSigningKey, subject: "admin\x00subject", expiresAt: testFixedNow.Add(time.Minute)},
		{name: "zero expiration", secret: testJWTSigningKey, subject: "admin-subject", expiresAt: time.Time{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			token, err := SignHS256Token(tc.secret, tc.subject, tc.expiresAt)
			require.Error(t, err)
			assert.Empty(t, token)
			assert.NotContains(t, err.Error(), testJWTSigningKey)
			if tc.subject != "" {
				assert.NotContains(t, err.Error(), tc.subject)
			}
		})
	}
}

func fixedClock(now time.Time) func() time.Time {
	return func() time.Time {
		return now
	}
}

func makeRawHS256JWT(secret, headerJSON, payloadJSON string) string {
	headerSeg := base64.RawURLEncoding.EncodeToString([]byte(headerJSON))
	payloadSeg := base64.RawURLEncoding.EncodeToString([]byte(payloadJSON))
	return signRawSegments(secret, headerSeg, payloadSeg)
}

func signRawSegments(secret, headerSeg, payloadSeg string) string {
	signingInput := headerSeg + "." + payloadSeg
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(signingInput))
	return signingInput + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func makeNonCanonicalBase64URL(t *testing.T, data []byte) string {
	t.Helper()
	require.NotEqual(t, 0, len(data)%3, "input length must not be divisible by 3 to have trailing base64 bits")

	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	encoded := base64.RawURLEncoding.EncodeToString(data)
	lastIdx := strings.IndexByte(alphabet, encoded[len(encoded)-1])
	require.GreaterOrEqual(t, lastIdx, 0)
	require.Equal(t, 0, lastIdx&1, "canonical base64url must have zero trailing bit")

	nonCanonical := encoded[:len(encoded)-1] + string(alphabet[lastIdx|1])
	decoded, err := base64.RawURLEncoding.DecodeString(nonCanonical)
	require.NoError(t, err)
	require.Equal(t, data, decoded)
	_, err = base64.RawURLEncoding.Strict().DecodeString(nonCanonical)
	require.Error(t, err)

	return nonCanonical
}
