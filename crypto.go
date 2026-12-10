package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"

	"golang.org/x/crypto/chacha20poly1305"
	"golang.org/x/crypto/hkdf"
	"golang.org/x/crypto/sha3"
)

// CryptoError represents encryption/decryption errors
var (
	ErrDecryptFailed = errors.New("decryption failed: data corrupted or wrong key")
	ErrEncryptFailed = errors.New("encryption failed")
)

// FieldCrypto handles field-level encryption using ChaCha20-Poly1305
type FieldCrypto struct {
	key         [32]byte // 256-bit key for ChaCha20-Poly1305
	lookupKey   [32]byte // separate key for HMAC lookup
}

// NewFieldCrypto creates a new FieldCrypto from a master key
func NewFieldCrypto(masterKey []byte) (*FieldCrypto, error) {
	if len(masterKey) != 32 {
		return nil, errors.New("master key must be 32 bytes")
	}
	fc := &FieldCrypto{}
	copy(fc.key[:], masterKey)

	// Derive separate key for HMAC lookup (deterministic)
	// Using HKDF with different info
	hkdf := hkdf.New(sha3.New256, masterKey, nil, []byte("usb-collector-lookup-key"))
	hkdf.Read(fc.lookupKey[:])

	return fc, nil
}

// GenerateMasterKey generates a new random 256-bit master key
func GenerateMasterKey() ([]byte, error) {
	key := make([]byte, 32)
	_, err := rand.Read(key)
	return key, err
}

// DeriveKey derives a 32-byte key from password using HKDF-SHA3-256
func DeriveKey(password, salt []byte) []byte {
	hkdf := hkdf.New(sha3.New256, password, salt, []byte("usb-collector-field-crypto"))
	key := make([]byte, 32)
	hkdf.Read(key)
	return key
}

// PathLookup computes deterministic HMAC-SHA256 for path indexing
func (fc *FieldCrypto) PathLookup(path string) string {
	h := hmac.New(sha256.New, fc.lookupKey[:])
	h.Write([]byte(path))
	return base64.StdEncoding.EncodeToString(h.Sum(nil))
}

// Encrypt encrypts plaintext and returns base64 encoded ciphertext
// Format: nonce(12) || ciphertext || tag(16) -> base64
func (fc *FieldCrypto) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil // Don't encrypt empty strings
	}

	aead, err := chacha20poly1305.NewX(fc.key[:])
	if err != nil {
		return "", ErrEncryptFailed
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", ErrEncryptFailed
	}

	ciphertext := aead.Seal(nil, nonce, []byte(plaintext), nil)
	// Combine nonce + ciphertext
	result := make([]byte, len(nonce)+len(ciphertext))
	copy(result, nonce)
	copy(result[len(nonce):], ciphertext)

	return base64.StdEncoding.EncodeToString(result), nil
}

// Decrypt decrypts base64 encoded ciphertext
func (fc *FieldCrypto) Decrypt(ciphertextB64 string) (string, error) {
	if ciphertextB64 == "" {
		return "", nil
	}

	data, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return "", ErrDecryptFailed
	}

	aead, err := chacha20poly1305.NewX(fc.key[:])
	if err != nil {
		return "", ErrDecryptFailed
	}

	nonceSize := aead.NonceSize()
	if len(data) < nonceSize {
		return "", ErrDecryptFailed
	}

	nonce := data[:nonceSize]
	ciphertext := data[nonceSize:]

	plaintext, err := aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", ErrDecryptFailed
	}

	return string(plaintext), nil
}

// EncryptBytes encrypts binary data
func (fc *FieldCrypto) EncryptBytes(data []byte) (string, error) {
	if len(data) == 0 {
		return "", nil
	}

	aead, err := chacha20poly1305.NewX(fc.key[:])
	if err != nil {
		return "", ErrEncryptFailed
	}

	nonce := make([]byte, aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", ErrEncryptFailed
	}

	ciphertext := aead.Seal(nil, nonce, data, nil)
	result := make([]byte, len(nonce)+len(ciphertext))
	copy(result, nonce)
	copy(result[len(nonce):], ciphertext)

	return base64.StdEncoding.EncodeToString(result), nil
}

// DecryptBytes decrypts to binary data
func (fc *FieldCrypto) DecryptBytes(ciphertextB64 string) ([]byte, error) {
	if ciphertextB64 == "" {
		return nil, nil
	}

	data, err := base64.StdEncoding.DecodeString(ciphertextB64)
	if err != nil {
		return nil, ErrDecryptFailed
	}

	aead, err := chacha20poly1305.NewX(fc.key[:])
	if err != nil {
		return nil, ErrDecryptFailed
	}

	nonceSize := aead.NonceSize()
	if len(data) < nonceSize {
		return nil, ErrDecryptFailed
	}

	nonce := data[:nonceSize]
	ciphertext := data[nonceSize:]

	return aead.Open(nil, nonce, ciphertext, nil)
}