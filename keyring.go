package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"

	"github.com/zalando/go-keyring"
)

// Keyring errors
var (
	ErrKeyNotFound = errors.New("master key not found in keyring")
	ErrKeyring     = errors.New("keyring operation failed")
)

const (
	keyringService = "usb-collector"
	keyringUser    = "master-key"
)

// KeyringManager handles OS-specific secure key storage
type KeyringManager struct{}

// NewKeyringManager creates a new keyring manager
func NewKeyringManager() *KeyringManager {
	return &KeyringManager{}
}

// StoreMasterKey stores the master key in OS keyring
func (km *KeyringManager) StoreMasterKey(key []byte) error {
	encoded := base64.StdEncoding.EncodeToString(key)
	err := keyring.Set(keyringService, keyringUser, encoded)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrKeyring, err)
	}
	return nil
}

// GetMasterKey retrieves the master key from OS keyring
func (km *KeyringManager) GetMasterKey() ([]byte, error) {
	encoded, err := keyring.Get(keyringService, keyringUser)
	if err != nil {
		if errors.Is(err, keyring.ErrNotFound) {
			return nil, ErrKeyNotFound
		}
		return nil, fmt.Errorf("%w: %v", ErrKeyring, err)
	}

	key, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, fmt.Errorf("invalid key format in keyring: %w", err)
	}

	if len(key) != 32 {
		return nil, errors.New("invalid key length in keyring")
	}

	return key, nil
}

// DeleteMasterKey removes the master key from OS keyring
func (km *KeyringManager) DeleteMasterKey() error {
	err := keyring.Delete(keyringService, keyringUser)
	if err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return fmt.Errorf("%w: %v", ErrKeyring, err)
	}
	return nil
}

// HasMasterKey checks if master key exists in keyring
func (km *KeyringManager) HasMasterKey() bool {
	_, err := keyring.Get(keyringService, keyringUser)
	return err == nil
}

// GetKeyringBackend returns the name of the backend being used
func (km *KeyringManager) GetKeyringBackend() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows Credential Manager (DPAPI)"
	case "darwin":
		return "macOS Keychain"
	case "linux":
		// go-keyring uses secret-service (gnome-keyring, kwallet, etc.)
		return "Secret Service (GNOME Keyring / KWallet)"
	default:
		return "Unknown"
	}
}

// InitializeKeyring ensures keyring is accessible and creates master key if needed
func (km *KeyringManager) InitializeKeyring() ([]byte, error) {
	// Try to get existing key
	key, err := km.GetMasterKey()
	if err == nil {
		return key, nil
	}

	if !errors.Is(err, ErrKeyNotFound) {
		return nil, err
	}

	// Generate new master key
	key, err = GenerateMasterKey()
	if err != nil {
		return nil, fmt.Errorf("failed to generate master key: %w", err)
	}

	// Store it
	if err := km.StoreMasterKey(key); err != nil {
		return nil, fmt.Errorf("failed to store master key: %w", err)
	}

	return key, nil
}