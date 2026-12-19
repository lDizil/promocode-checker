package crypto

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseKeyFormats(t *testing.T) {
	rawKey := bytes.Repeat([]byte{0x42}, KeySize)

	tests := []struct {
		name  string
		input string
	}{
		{name: "hex", input: hex.EncodeToString(rawKey)},
		{name: "std base64", input: base64.StdEncoding.EncodeToString(rawKey)},
		{name: "raw base64", input: base64.RawStdEncoding.EncodeToString(rawKey)},
		{name: "url base64", input: base64.URLEncoding.EncodeToString(rawKey)},
		{name: "raw url base64", input: base64.RawURLEncoding.EncodeToString(rawKey)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseKey("  " + tc.input + "\n")
			require.NoError(t, err)
			assert.Equal(t, rawKey, got)
		})
	}
}

func TestParseKeyRejectsInvalid(t *testing.T) {
	badInputs := []string{
		"",
		"   ",
		"short",
		hex.EncodeToString(bytes.Repeat([]byte{0x01}, 16)),
		base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x01}, 31)),
		base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x01}, 33)),
	}
	for _, raw := range badInputs {
		_, err := ParseKey(raw)
		require.ErrorIs(t, err, ErrInvalidKey)
	}
}

func TestCipherRoundTripAndTamperDetection(t *testing.T) {
	keyA := bytes.Repeat([]byte{0x11}, KeySize)
	keyB := bytes.Repeat([]byte{0x22}, KeySize)

	cipherA, err := NewCipher(keyA)
	require.NoError(t, err)
	cipherB, err := NewCipher(keyB)
	require.NoError(t, err)

	plaintext := []byte(`{"cookies":[{"name":"Session_id","value":"secret-cookie-value"}]}`)

	ct1, err := cipherA.Encrypt(plaintext)
	require.NoError(t, err)
	ct2, err := cipherA.Encrypt(plaintext)
	require.NoError(t, err)
	assert.NotEqual(t, ct1, ct2, "each encryption must use a fresh random nonce")
	assert.NotContains(t, string(ct1), "secret-cookie-value")

	got, err := cipherA.Decrypt(ct1)
	require.NoError(t, err)
	assert.Equal(t, plaintext, got)

	_, err = cipherB.Decrypt(ct1)
	require.ErrorIs(t, err, ErrInvalidCiphertext)

	tampered := bytes.Clone(ct1)
	tampered[len(tampered)-1] ^= 0x01
	_, err = cipherA.Decrypt(tampered)
	require.ErrorIs(t, err, ErrInvalidCiphertext)

	badVersion := bytes.Clone(ct1)
	badVersion[0] = 2
	_, err = cipherA.Decrypt(badVersion)
	require.ErrorIs(t, err, ErrInvalidCiphertext)

	_, err = cipherA.Decrypt(ct1[:5])
	require.ErrorIs(t, err, ErrInvalidCiphertext)

	_, err = cipherA.Encrypt(nil)
	require.ErrorIs(t, err, ErrEmptyPlaintext)
}
