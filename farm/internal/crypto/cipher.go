package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
)

const (
	// KeySize is the required AES-256 key length in bytes.
	KeySize = 32

	ciphertextVersion byte = 1
)

var (
	ErrInvalidKey        = errors.New("session encryption key must decode to exactly 32 bytes")
	ErrEmptyPlaintext    = errors.New("plaintext must not be empty")
	ErrInvalidCiphertext = errors.New("invalid or corrupted ciphertext")
)

// Cipher performs authenticated AES-256-GCM encryption for session secrets and proxy credentials.
type Cipher struct {
	aead cipher.AEAD
}

// ParseKey decodes a 32-byte encryption key from hex (64 chars) or base64 (standard/raw/url).
func ParseKey(raw string) ([]byte, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, ErrInvalidKey
	}

	if len(trimmed) == KeySize*2 {
		if key, err := hex.DecodeString(trimmed); err == nil && len(key) == KeySize {
			return key, nil
		}
	}

	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	for _, enc := range encodings {
		if key, err := enc.DecodeString(trimmed); err == nil && len(key) == KeySize {
			return key, nil
		}
	}

	return nil, ErrInvalidKey
}

// NewCipher constructs an AES-256-GCM cipher from a 32-byte key.
func NewCipher(key []byte) (*Cipher, error) {
	if len(key) != KeySize {
		return nil, ErrInvalidKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("create aes cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm aead: %w", err)
	}
	return &Cipher{aead: aead}, nil
}

// NewCipherFromString parses an encoded key string and constructs a Cipher.
func NewCipherFromString(raw string) (*Cipher, error) {
	key, err := ParseKey(raw)
	if err != nil {
		return nil, err
	}
	return NewCipher(key)
}

// Encrypt seals plaintext into [version(1) || nonce(12) || ciphertext+tag].
func (c *Cipher) Encrypt(plaintext []byte) ([]byte, error) {
	if len(plaintext) == 0 {
		return nil, ErrEmptyPlaintext
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, fmt.Errorf("generate nonce: %w", err)
	}
	sealed := c.aead.Seal(nil, nonce, plaintext, []byte{ciphertextVersion})
	out := make([]byte, 0, 1+len(nonce)+len(sealed))
	out = append(out, ciphertextVersion)
	out = append(out, nonce...)
	out = append(out, sealed...)
	return out, nil
}

// Decrypt verifies and decrypts a versioned AES-256-GCM payload.
func (c *Cipher) Decrypt(ciphertext []byte) ([]byte, error) {
	nonceSize := c.aead.NonceSize()
	minLen := 1 + nonceSize + c.aead.Overhead()
	if len(ciphertext) < minLen {
		return nil, ErrInvalidCiphertext
	}
	if ciphertext[0] != ciphertextVersion {
		return nil, ErrInvalidCiphertext
	}
	nonce := ciphertext[1 : 1+nonceSize]
	sealed := ciphertext[1+nonceSize:]
	plaintext, err := c.aead.Open(nil, nonce, sealed, []byte{ciphertextVersion})
	if err != nil {
		return nil, ErrInvalidCiphertext
	}
	return plaintext, nil
}
