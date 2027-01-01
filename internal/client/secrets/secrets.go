package secrets

import (
	"encoding/json"
	"errors"
	"maps"
	"sync"

	"github.com/egoist/mygo"
)

const (
	vaultKey     = "vault_v1"
	vaultVersion = 1
)

var (
	errReservedSecretKey = errors.New("secret key is reserved")
	errCorruptVault      = errors.New("keychain vault payload is corrupt")
)

// SecretStore abstracts OS credential storage (Keychain / Keystore / Credential Manager).
type SecretStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

type keychainBackend interface {
	Get(key string) ([]byte, error)
	Set(key string, value []byte) error
	Delete(key string) error
}

type mygoKeychainBackend struct{}

func (mygoKeychainBackend) Get(key string) ([]byte, error)     { return mygo.Secrets.Get(key) }
func (mygoKeychainBackend) Set(key string, value []byte) error { return mygo.Secrets.Set(key, value) }
func (mygoKeychainBackend) Delete(key string) error            { return mygo.Secrets.Delete(key) }

type vaultPayload struct {
	Version int               `json:"v"`
	Entries map[string]string `json:"entries"`
}

// KeychainSecrets persists client credentials (sync tokens and AI API keys) inside a single
// OS Keychain vault item with an in-process read cache to avoid repeated macOS Keychain prompts.
// Legacy per-key items from <=0.1.3 are lazily migrated into the vault on first read.
type KeychainSecrets struct {
	prefix        string
	backend       keychainBackend
	mu            sync.Mutex
	loaded        bool
	entries       map[string]string
	legacyChecked map[string]bool
}

// NewKeychainSecrets creates a Keychain-backed SecretStore with an optional key namespace prefix.
func NewKeychainSecrets(prefix string) *KeychainSecrets {
	return newKeychainSecretsWithBackend(prefix, mygoKeychainBackend{})
}

func newKeychainSecretsWithBackend(prefix string, backend keychainBackend) *KeychainSecrets {
	return &KeychainSecrets{
		prefix:        prefix,
		backend:       backend,
		legacyChecked: map[string]bool{},
	}
}

func (k *KeychainSecrets) fullKey(key string) string {
	if k.prefix == "" {
		return key
	}
	return k.prefix + ":" + key
}

func (k *KeychainSecrets) loadVaultLocked() error {
	if k.loaded {
		return nil
	}
	raw, err := k.backend.Get(k.fullKey(vaultKey))
	if errors.Is(err, mygo.ErrSecretNotFound) {
		k.entries = map[string]string{}
		k.loaded = true
		return nil
	}
	if err != nil {
		return err
	}
	var payload vaultPayload
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Version != vaultVersion {
		return errCorruptVault
	}
	if payload.Entries == nil {
		payload.Entries = map[string]string{}
	}
	k.entries = payload.Entries
	k.loaded = true
	return nil
}

func (k *KeychainSecrets) persistVaultLocked(entries map[string]string) error {
	raw, err := json.Marshal(vaultPayload{
		Version: vaultVersion,
		Entries: entries,
	})
	if err != nil {
		return errors.New("encode keychain vault failed")
	}
	return k.backend.Set(k.fullKey(vaultKey), raw)
}

func (k *KeychainSecrets) migrateLegacyKeyLocked(key string) (string, error) {
	legacyKey := k.fullKey(key)
	raw, err := k.backend.Get(legacyKey)
	if errors.Is(err, mygo.ErrSecretNotFound) {
		k.legacyChecked[key] = true
		return "", nil
	}
	if err != nil {
		return "", err
	}
	val := string(raw)
	next := maps.Clone(k.entries)
	next[key] = val
	if err := k.persistVaultLocked(next); err == nil {
		k.entries = next
		if delErr := k.backend.Delete(legacyKey); delErr == nil || errors.Is(delErr, mygo.ErrSecretNotFound) {
			k.legacyChecked[key] = true
		}
	}
	return val, nil
}

func (k *KeychainSecrets) Get(key string) (string, error) {
	if key == "" || key == vaultKey {
		return "", errReservedSecretKey
	}
	k.mu.Lock()
	defer k.mu.Unlock()

	if err := k.loadVaultLocked(); err != nil {
		return "", err
	}
	if val, ok := k.entries[key]; ok {
		return val, nil
	}
	if k.legacyChecked[key] {
		return "", nil
	}
	return k.migrateLegacyKeyLocked(key)
}

func (k *KeychainSecrets) Set(key, value string) error {
	if key == "" || key == vaultKey {
		return errReservedSecretKey
	}
	k.mu.Lock()
	defer k.mu.Unlock()

	if err := k.loadVaultLocked(); err != nil {
		return err
	}
	next := maps.Clone(k.entries)
	next[key] = value
	if err := k.persistVaultLocked(next); err != nil {
		return err
	}
	k.entries = next
	if !k.legacyChecked[key] {
		if delErr := k.backend.Delete(k.fullKey(key)); delErr == nil || errors.Is(delErr, mygo.ErrSecretNotFound) {
			k.legacyChecked[key] = true
		}
	}
	return nil
}

func (k *KeychainSecrets) Delete(key string) error {
	if key == "" || key == vaultKey {
		return errReservedSecretKey
	}
	k.mu.Lock()
	defer k.mu.Unlock()

	if err := k.loadVaultLocked(); err != nil {
		return err
	}
	if _, ok := k.entries[key]; ok {
		next := maps.Clone(k.entries)
		delete(next, key)
		if len(next) == 0 {
			if err := k.backend.Delete(k.fullKey(vaultKey)); err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
				return err
			}
		} else if err := k.persistVaultLocked(next); err != nil {
			return err
		}
		k.entries = next
	}
	if !k.legacyChecked[key] {
		if err := k.backend.Delete(k.fullKey(key)); err != nil && !errors.Is(err, mygo.ErrSecretNotFound) {
			return err
		}
		k.legacyChecked[key] = true
	}
	return nil
}

// MemorySecrets is an in-memory SecretStore used by automated tests.
type MemorySecrets struct {
	mu   sync.Mutex
	vals map[string]string
}

// NewMemorySecrets returns an isolated in-memory SecretStore.
func NewMemorySecrets() *MemorySecrets {
	return &MemorySecrets{vals: make(map[string]string)}
}

func (m *MemorySecrets) Get(key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.vals[key], nil
}

func (m *MemorySecrets) Set(key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.vals[key] = value
	return nil
}

func (m *MemorySecrets) Delete(key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.vals, key)
	return nil
}
