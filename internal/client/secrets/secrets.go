package secrets

import (
	"errors"
	"sync"

	"github.com/egoist/mygo"
)

// SecretStore abstracts OS credential storage (Keychain / Keystore / Credential Manager).
type SecretStore interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// KeychainSecrets persists client credentials (sync tokens and AI API keys) in the host OS credential store via mygo.Secrets.
type KeychainSecrets struct {
	prefix string
}

// NewKeychainSecrets creates a Keychain-backed SecretStore with an optional key namespace prefix.
func NewKeychainSecrets(prefix string) *KeychainSecrets {
	return &KeychainSecrets{prefix: prefix}
}

func (k *KeychainSecrets) fullKey(key string) string {
	if k.prefix == "" {
		return key
	}
	return k.prefix + ":" + key
}

func (k *KeychainSecrets) Get(key string) (string, error) {
	b, err := mygo.Secrets.Get(k.fullKey(key))
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (k *KeychainSecrets) Set(key, value string) error {
	return mygo.Secrets.Set(k.fullKey(key), []byte(value))
}

func (k *KeychainSecrets) Delete(key string) error {
	err := mygo.Secrets.Delete(k.fullKey(key))
	if errors.Is(err, mygo.ErrSecretNotFound) {
		return nil
	}
	return err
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
