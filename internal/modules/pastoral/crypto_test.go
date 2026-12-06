package pastoral

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTier3Cipher_EncryptDecryptAndFailClosed(t *testing.T) {
	rawKey := make([]byte, 32)
	_, err := rand.Read(rawKey)
	require.NoError(t, err)

	hexKey := hex.EncodeToString(rawKey)
	b64Key := base64.StdEncoding.EncodeToString(rawKey)

	// 1. Valid 64-char hex key round-trip
	cHex := NewTier3CipherWithKeyProvider(func() string { return hexKey })
	secretText := "Catatan safeguarding sangat rahasia: perlu pendampingan keluarga."
	ct1, err := cHex.Encrypt(secretText)
	require.NoError(t, err)
	assert.NotEqual(t, secretText, ct1)
	assert.Contains(t, ct1, "v1:")

	// Random nonce ensures two encryptions produce distinct ciphertexts
	ct2, err := cHex.Encrypt(secretText)
	require.NoError(t, err)
	assert.NotEqual(t, ct1, ct2)

	pt, err := cHex.Decrypt(ct1)
	require.NoError(t, err)
	assert.Equal(t, secretText, pt)

	// 2. Same 32-byte key in base64 decrypts seamlessly
	cB64 := NewTier3CipherWithKeyProvider(func() string { return b64Key })
	ptB64, err := cB64.Decrypt(ct1)
	require.NoError(t, err)
	assert.Equal(t, secretText, ptB64)

	// 3. Fail-closed when key is missing or malformed
	cEmpty := NewTier3CipherWithKeyProvider(func() string { return "" })
	_, err = cEmpty.Encrypt(secretText)
	assert.ErrorIs(t, err, ErrEncryptionFailure)
	_, err = cEmpty.Decrypt(ct1)
	assert.ErrorIs(t, err, ErrEncryptionFailure)

	cShort := NewTier3CipherWithKeyProvider(func() string { return "too-short-key" })
	_, err = cShort.Encrypt(secretText)
	assert.ErrorIs(t, err, ErrEncryptionFailure)

	// 4. Fail-closed on wrong key or tampered ciphertext
	wrongKey := make([]byte, 32)
	_, _ = rand.Read(wrongKey)
	cWrong := NewTier3CipherWithKeyProvider(func() string { return hex.EncodeToString(wrongKey) })
	_, err = cWrong.Decrypt(ct1)
	assert.ErrorIs(t, err, ErrEncryptionFailure)

	tampered := ct1[:len(ct1)-2] + "AA"
	_, err = cHex.Decrypt(tampered)
	assert.ErrorIs(t, err, ErrEncryptionFailure)

	_, err = cHex.Decrypt("plaintext-without-prefix")
	assert.ErrorIs(t, err, ErrEncryptionFailure)
}
