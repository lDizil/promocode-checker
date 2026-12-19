package grpcserver

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func TestVerifyNodeToken(t *testing.T) {
	expected := []byte("secret-node-token-0123456789abcdef")

	err := verifyNodeToken(t.Context(), expected)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))

	wrongCtx := metadata.NewIncomingContext(t.Context(), metadata.Pairs(NodeAuthHeader, "wrong"))
	err = verifyNodeToken(wrongCtx, expected)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))

	dupCtx := metadata.NewIncomingContext(t.Context(), metadata.Pairs(
		NodeAuthHeader, string(expected),
		NodeAuthHeader, string(expected),
	))
	err = verifyNodeToken(dupCtx, expected)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))

	okCtx := metadata.NewIncomingContext(t.Context(), metadata.Pairs(NodeAuthHeader, string(expected)))
	require.NoError(t, verifyNodeToken(okCtx, expected))
}

func TestBuildServerCredentialsValidation(t *testing.T) {
	creds, enabled, err := BuildServerCredentials(TLSConfig{})
	require.NoError(t, err)
	assert.False(t, enabled)
	assert.Nil(t, creds)

	_, _, err = BuildServerCredentials(TLSConfig{CertFile: "/nonexistent/cert.pem"})
	require.Error(t, err)

	_, _, err = BuildServerCredentials(TLSConfig{CertFile: "/nonexistent/cert.pem", KeyFile: "/nonexistent/key.pem"})
	require.Error(t, err)
}

func TestUnaryAuthInterceptor(t *testing.T) {
	interceptor := unaryAuthInterceptor("expected-token-0123456789abcdefgh")
	called := false
	handler := func(_ context.Context, _ any) (any, error) {
		called = true
		return "ok", nil
	}

	_, err := interceptor(t.Context(), nil, nil, handler)
	assert.Equal(t, codes.Unauthenticated, status.Code(err))
	assert.False(t, called)

	okCtx := metadata.NewIncomingContext(t.Context(), metadata.Pairs(NodeAuthHeader, "expected-token-0123456789abcdefgh"))
	resp, err := interceptor(okCtx, nil, nil, handler)
	require.NoError(t, err)
	assert.Equal(t, "ok", resp)
	assert.True(t, called)
}
