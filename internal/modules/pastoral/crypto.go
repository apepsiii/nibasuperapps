package pastoral

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"strings"

	"nibasuperapps/internal/config"
)

const cipherPrefixV1 = "v1:"

// Tier3Cipher encrypts and decrypts sensitive Tier 3 wellbeing notes using AES-256-GCM.
// It strictly fails closed whenever the key is absent, malformed, or authentication fails.
type Tier3Cipher struct {
	keyProvider func() string
}

// NewTier3Cipher constructs a Tier3Cipher using the configured application key provider.
func NewTier3Cipher() *Tier3Cipher {
	return &Tier3Cipher{
		keyProvider: config.GetWellbeingEncryptionKey,
	}
}

// NewTier3CipherWithKeyProvider constructs a Tier3Cipher with an explicit key resolver (primarily for tests).
func NewTier3CipherWithKeyProvider(provider func() string) *Tier3Cipher {
	return &Tier3Cipher{keyProvider: provider}
}

func (c *Tier3Cipher) resolveKey() ([]byte, error) {
	if c == nil || c.keyProvider == nil {
		return nil, fmt.Errorf("%w: penyedia kunci enkripsi tidak tersedia", ErrEncryptionFailure)
	}
	raw := strings.TrimSpace(c.keyProvider())
	if raw == "" {
		return nil, fmt.Errorf("%w: WELLBEING_ENCRYPTION_KEY belum dikonfigurasi", ErrEncryptionFailure)
	}

	// Support 64-char hex (32 bytes)
	if len(raw) == 64 {
		if decoded, err := hex.DecodeString(raw); err == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}

	// Support standard or URL-safe base64 (with or without padding) decoding to 32 bytes
	for _, enc := range []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	} {
		if decoded, err := enc.DecodeString(raw); err == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}

	return nil, fmt.Errorf("%w: kunci enkripsi harus tepat 32 byte (64 hex atau base64)", ErrEncryptionFailure)
}

func (c *Tier3Cipher) newAEAD() (cipher.AEAD, error) {
	key, err := c.resolveKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEncryptionFailure, err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrEncryptionFailure, err)
	}
	return gcm, nil
}

// Encrypt encrypts plaintext with a fresh random 12-byte nonce using AES-256-GCM.
func (c *Tier3Cipher) Encrypt(plaintext string) (string, error) {
	gcm, err := c.newAEAD()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("%w: gagal membuat nonce acak", ErrEncryptionFailure)
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return cipherPrefixV1 + base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt authenticates and decrypts a Tier 3 encrypted payload. Fail-closed on any tamper or key mismatch.
func (c *Tier3Cipher) Decrypt(payload string) (string, error) {
	if !strings.HasPrefix(payload, cipherPrefixV1) {
		return "", fmt.Errorf("%w: format ciphertext tidak dikenali", ErrEncryptionFailure)
	}
	gcm, err := c.newAEAD()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(payload, cipherPrefixV1))
	if err != nil {
		return "", fmt.Errorf("%w: payload ciphertext rusak", ErrEncryptionFailure)
	}
	nonceSize := gcm.NonceSize()
	if len(raw) <= nonceSize {
		return "", fmt.Errorf("%w: ukuran ciphertext tidak valid", ErrEncryptionFailure)
	}
	nonce, ct := raw[:nonceSize], raw[nonceSize:]
	plain, err := gcm.Open(nil, nonce, ct, nil)
	if err != nil {
		return "", fmt.Errorf("%w: verifikasi tag AES-GCM gagal", ErrEncryptionFailure)
	}
	return string(plain), nil
}
