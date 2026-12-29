package main

import (
	"testing"

	"github.com/futuretea/tickgo/internal/client/secrets"
)

func TestNewSecretStorePolicy(t *testing.T) {
	t.Run("production default uses KeychainSecrets", func(t *testing.T) {
		got := newSecretStore(false, "", "", "dev-1")
		if _, ok := got.(*secrets.KeychainSecrets); !ok {
			t.Fatalf("production default = %T, want *secrets.KeychainSecrets", got)
		}
	})

	t.Run("production with TICKGO_DATA_DIR uses KeychainSecrets", func(t *testing.T) {
		got := newSecretStore(false, "", "/tmp/custom-data", "dev-1")
		if _, ok := got.(*secrets.KeychainSecrets); !ok {
			t.Fatalf("production custom data dir = %T, want *secrets.KeychainSecrets", got)
		}
	})

	t.Run("mygo dev default uses MemorySecrets to avoid ad-hoc Keychain prompts", func(t *testing.T) {
		got := newSecretStore(true, "", "", "dev-1")
		if _, ok := got.(*secrets.MemorySecrets); !ok {
			t.Fatalf("dev default = %T, want *secrets.MemorySecrets", got)
		}
	})

	t.Run("TICKGO_MEMORY_SECRETS=0 forces KeychainSecrets in dev", func(t *testing.T) {
		got := newSecretStore(true, "0", "", "dev-1")
		if _, ok := got.(*secrets.KeychainSecrets); !ok {
			t.Fatalf("dev override 0 = %T, want *secrets.KeychainSecrets", got)
		}
	})

	t.Run("TICKGO_MEMORY_SECRETS=1 forces MemorySecrets", func(t *testing.T) {
		got := newSecretStore(false, "1", "", "dev-1")
		if _, ok := got.(*secrets.MemorySecrets); !ok {
			t.Fatalf("explicit override 1 = %T, want *secrets.MemorySecrets", got)
		}
	})
}

func TestResolveAppVersion(t *testing.T) {
	if got := resolveAppVersion(" 0.2.0 ", "0.1.0"); got != "0.2.0" {
		t.Fatalf("resolveAppVersion(packaged) = %q, want 0.2.0", got)
	}
	if got := resolveAppVersion("   ", "0.1.0"); got != "0.1.0" {
		t.Fatalf("resolveAppVersion(blank) = %q, want 0.1.0", got)
	}
	if got := resolveAppVersion("", "0.1.0"); got != "0.1.0" {
		t.Fatalf("resolveAppVersion(empty) = %q, want 0.1.0", got)
	}
}
