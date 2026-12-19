package grpcserver

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"strings"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const NodeAuthHeader = "x-farm-node-token"

type TLSConfig struct {
	CertFile     string
	KeyFile      string
	ClientCAFile string
}

func BuildServerCredentials(cfg TLSConfig) (creds credentials.TransportCredentials, enabled bool, err error) {
	if cfg.CertFile == "" && cfg.KeyFile == "" {
		return nil, false, nil
	}
	if cfg.CertFile == "" || cfg.KeyFile == "" {
		return nil, false, errors.New("both TLS cert and key files are required")
	}

	cert, err := tls.LoadX509KeyPair(cfg.CertFile, cfg.KeyFile)
	if err != nil {
		return nil, false, fmt.Errorf("load gRPC TLS key pair: %w", err)
	}

	tlsCfg := &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
	}

	if cfg.ClientCAFile != "" {
		caBytes, readErr := os.ReadFile(cfg.ClientCAFile)
		if readErr != nil {
			return nil, false, fmt.Errorf("read gRPC client CA file: %w", readErr)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caBytes) {
			return nil, false, errors.New("parse gRPC client CA certificate")
		}
		tlsCfg.ClientCAs = pool
		tlsCfg.ClientAuth = tls.RequireAndVerifyClientCert
	}

	return credentials.NewTLS(tlsCfg), true, nil
}

func unaryAuthInterceptor(expectedToken string) grpc.UnaryServerInterceptor {
	expected := []byte(expectedToken)
	return func(
		ctx context.Context,
		req any,
		_ *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		if err := verifyNodeToken(ctx, expected); err != nil {
			return nil, err
		}
		return handler(ctx, req)
	}
}

func streamAuthInterceptor(expectedToken string) grpc.StreamServerInterceptor {
	expected := []byte(expectedToken)
	return func(
		srv any,
		ss grpc.ServerStream,
		_ *grpc.StreamServerInfo,
		handler grpc.StreamHandler,
	) error {
		if err := verifyNodeToken(ss.Context(), expected); err != nil {
			return err
		}
		return handler(srv, ss)
	}
}

func verifyNodeToken(ctx context.Context, expected []byte) error {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return status.Error(codes.Unauthenticated, "missing authentication metadata")
	}
	values := md.Get(NodeAuthHeader)
	if len(values) != 1 {
		return status.Error(codes.Unauthenticated, "missing or duplicate node token")
	}
	provided := strings.TrimSpace(values[0])
	if subtle.ConstantTimeCompare([]byte(provided), expected) != 1 {
		return status.Error(codes.Unauthenticated, "invalid node token")
	}
	return nil
}
