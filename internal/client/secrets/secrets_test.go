package secrets

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/egoist/mygo"
)

type fakeKeychain struct {
	mu          sync.Mutex
	data        map[string][]byte
	getCalls    map[string]int
	setCalls    map[string]int
	deleteCalls map[string]int
	getErr      map[string]error
	setErr      map[string]error
	deleteErr   map[string]error
}

func newFakeKeychain() *fakeKeychain {
	return &fakeKeychain{
		data:        map[string][]byte{},
		getCalls:    map[string]int{},
		setCalls:    map[string]int{},
		deleteCalls: map[string]int{},
		getErr:      map[string]error{},
		setErr:      map[string]error{},
		deleteErr:   map[string]error{},
	}
}

func (f *fakeKeychain) Get(key string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.getCalls[key]++
	if err := f.getErr[key]; err != nil {
		return nil, err
	}
	v, ok := f.data[key]
	if !ok {
		return nil, mygo.ErrSecretNotFound
	}
	out := make([]byte, len(v))
	copy(out, v)
	return out, nil
}

func (f *fakeKeychain) Set(key string, value []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setCalls[key]++
	if err := f.setErr[key]; err != nil {
		return err
	}
	cp := make([]byte, len(value))
	copy(cp, value)
	f.data[key] = cp
	return nil
}

func (f *fakeKeychain) Delete(key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deleteCalls[key]++
	if err := f.deleteErr[key]; err != nil {
		return err
	}
	if _, ok := f.data[key]; !ok {
		return mygo.ErrSecretNotFound
	}
	delete(f.data, key)
	return nil
}

func TestKeychainSecretsSingleVaultAndCache(t *testing.T) {
	fk := newFakeKeychain()
	s1 := newKeychainSecretsWithBackend("", fk)

	if err := s1.Set("sync_refresh_token", "ref-1"); err != nil {
		t.Fatalf("Set refresh: %v", err)
	}
	if err := s1.Set("sync_access_token", "acc-1"); err != nil {
		t.Fatalf("Set access: %v", err)
	}
	if err := s1.Set("ai_api_key:openai", "sk-secret"); err != nil {
		t.Fatalf("Set ai key: %v", err)
	}

	// Only one Keychain item ("vault_v1") should exist in backend storage.
	if len(fk.data) != 1 || len(fk.data[vaultKey]) == 0 {
		t.Fatalf("expected single vault item, got keys: %v", fk.data)
	}

	// Simulate app restart with a fresh KeychainSecrets instance: all 3 reads should trigger ONLY 1 OS Keychain Get.
	fk.getCalls = map[string]int{}
	s2 := newKeychainSecretsWithBackend("", fk)

	gotRef, err := s2.Get("sync_refresh_token")
	if err != nil || gotRef != "ref-1" {
		t.Fatalf("Get refresh = (%q, %v), want (ref-1, nil)", gotRef, err)
	}
	gotAcc, err := s2.Get("sync_access_token")
	if err != nil || gotAcc != "acc-1" {
		t.Fatalf("Get access = (%q, %v), want (acc-1, nil)", gotAcc, err)
	}
	gotAI, err := s2.Get("ai_api_key:openai")
	if err != nil || gotAI != "sk-secret" {
		t.Fatalf("Get ai = (%q, %v), want (sk-secret, nil)", gotAI, err)
	}
	// Repeat reads hit in-memory cache with zero additional backend calls.
	for range 5 {
		if _, err := s2.Get("sync_access_token"); err != nil {
			t.Fatalf("cached Get failed: %v", err)
		}
	}

	totalGets := 0
	for _, n := range fk.getCalls {
		totalGets += n
	}
	if totalGets != 1 || fk.getCalls[vaultKey] != 1 {
		t.Fatalf("expected exactly 1 OS Keychain Get across all startup reads, got %v", fk.getCalls)
	}
}

func TestKeychainSecretsLazyLegacyMigration(t *testing.T) {
	fk := newFakeKeychain()
	fk.data["sync_refresh_token"] = []byte("legacy-ref")
	fk.data["sync_access_token"] = []byte("legacy-acc")
	fk.data["ai_api_key:deepseek"] = []byte("legacy-dk")

	s := newKeychainSecretsWithBackend("", fk)

	if v, err := s.Get("sync_refresh_token"); err != nil || v != "legacy-ref" {
		t.Fatalf("migrate refresh = (%q, %v)", v, err)
	}
	if v, err := s.Get("sync_access_token"); err != nil || v != "legacy-acc" {
		t.Fatalf("migrate access = (%q, %v)", v, err)
	}
	if v, err := s.Get("ai_api_key:deepseek"); err != nil || v != "legacy-dk" {
		t.Fatalf("migrate ai = (%q, %v)", v, err)
	}

	// Legacy items must be deleted and consolidated into vault_v1.
	for _, legacy := range []string{"sync_refresh_token", "sync_access_token", "ai_api_key:deepseek"} {
		if _, exists := fk.data[legacy]; exists {
			t.Fatalf("expected legacy key %q to be deleted after migration", legacy)
		}
	}
	if _, exists := fk.data[vaultKey]; !exists {
		t.Fatalf("expected %q to exist after migration", vaultKey)
	}

	// Absent key is probed once and memoized in legacyChecked.
	if v, err := s.Get("ai_api_key:openai"); err != nil || v != "" {
		t.Fatalf("absent key = (%q, %v)", v, err)
	}
	if v, err := s.Get("ai_api_key:openai"); err != nil || v != "" {
		t.Fatalf("absent key second read = (%q, %v)", v, err)
	}
	if fk.getCalls["ai_api_key:openai"] != 1 {
		t.Fatalf("expected absent legacy key to be checked once, got %d", fk.getCalls["ai_api_key:openai"])
	}
}

func TestKeychainSecretsMigrationFailurePreservesLegacyItem(t *testing.T) {
	fk := newFakeKeychain()
	fk.data["sync_refresh_token"] = []byte("legacy-ref")
	fk.setErr[vaultKey] = errors.New("keychain write refused")

	s := newKeychainSecretsWithBackend("", fk)
	v, err := s.Get("sync_refresh_token")
	if err != nil || v != "legacy-ref" {
		t.Fatalf("Get during vault write failure = (%q, %v), want (legacy-ref, nil)", v, err)
	}
	if _, exists := fk.data["sync_refresh_token"]; !exists {
		t.Fatalf("legacy key must NOT be deleted when vault persist fails")
	}

	// Once writes recover, the next read completes migration cleanly.
	delete(fk.setErr, vaultKey)
	if v, err := s.Get("sync_refresh_token"); err != nil || v != "legacy-ref" {
		t.Fatalf("retry Get = (%q, %v)", v, err)
	}
	if _, exists := fk.data["sync_refresh_token"]; exists {
		t.Fatalf("legacy key should be cleaned up once migration succeeds")
	}
}

func TestKeychainSecretsErrorIsolationAndNoClobber(t *testing.T) {
	fk := newFakeKeychain()
	// Seed an existing vault item so we can verify locked/failed load never clobbers it.
	seed := newKeychainSecretsWithBackend("dev1", fk)
	if err := seed.Set("sync_refresh_token", "keep-me"); err != nil {
		t.Fatalf("seed Set: %v", err)
	}

	ioErr := errors.New("user canceled keychain prompt")
	fk.getErr["dev1:"+vaultKey] = ioErr
	s := newKeychainSecretsWithBackend("dev1", fk)

	if _, err := s.Get("sync_refresh_token"); !errors.Is(err, ioErr) {
		t.Fatalf("Get error = %v, want %v", err, ioErr)
	}
	// Set must fail rather than overwriting the unread vault with partial data.
	if err := s.Set("sync_access_token", "new-acc"); !errors.Is(err, ioErr) {
		t.Fatalf("Set error = %v, want %v", err, ioErr)
	}
	if err := s.Delete("sync_refresh_token"); !errors.Is(err, ioErr) {
		t.Fatalf("Delete error = %v, want %v", err, ioErr)
	}

	// After Keychain unlocks, previously stored secret is still intact and load succeeds.
	delete(fk.getErr, "dev1:"+vaultKey)
	got, err := s.Get("sync_refresh_token")
	if err != nil || got != "keep-me" {
		t.Fatalf("recovered Get = (%q, %v), want (keep-me, nil)", got, err)
	}
}

func TestKeychainSecretsCorruptVaultDoesNotLeakBytes(t *testing.T) {
	fk := newFakeKeychain()
	fk.data[vaultKey] = []byte("not-json-sk-super-secret-value")
	s := newKeychainSecretsWithBackend("", fk)

	_, err := s.Get("sync_access_token")
	if !errors.Is(err, errCorruptVault) {
		t.Fatalf("Get corrupt vault error = %v, want errCorruptVault", err)
	}
	if strings.Contains(err.Error(), "super-secret") {
		t.Fatalf("corrupt vault error leaked raw secret bytes: %q", err.Error())
	}
}

func TestKeychainSecretsDeleteCleansVaultAndLegacy(t *testing.T) {
	fk := newFakeKeychain()
	fk.data["ai_api_key:openai"] = []byte("old-legacy")
	s := newKeychainSecretsWithBackend("", fk)

	if err := s.Set("sync_refresh_token", "ref"); err != nil {
		t.Fatalf("Set refresh: %v", err)
	}
	if err := s.Delete("ai_api_key:openai"); err != nil {
		t.Fatalf("Delete legacy key: %v", err)
	}
	if _, exists := fk.data["ai_api_key:openai"]; exists {
		t.Fatalf("Delete must remove unmigrated legacy key")
	}

	// Deleting the last vault entry removes vault_v1 from Keychain completely.
	if err := s.Delete("sync_refresh_token"); err != nil {
		t.Fatalf("Delete last vault key: %v", err)
	}
	if len(fk.data) != 0 {
		t.Fatalf("expected empty backend after deleting last secret, got %v", fk.data)
	}
}

func TestKeychainSecretsConcurrentStartupSingleLoad(t *testing.T) {
	fk := newFakeKeychain()
	seed := newKeychainSecretsWithBackend("", fk)
	_ = seed.Set("sync_refresh_token", "ref")
	_ = seed.Set("sync_access_token", "acc")
	_ = seed.Set("ai_api_key:openai", "sk-1")
	fk.getCalls = map[string]int{}

	s := newKeychainSecretsWithBackend("", fk)
	keys := []string{"sync_refresh_token", "sync_access_token", "ai_api_key:openai"}

	var wg sync.WaitGroup
	for i := range 24 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			v, err := s.Get(keys[idx%len(keys)])
			if err != nil || v == "" {
				t.Errorf("concurrent Get(%s) = (%q, %v)", keys[idx%len(keys)], v, err)
			}
		}(i)
	}
	wg.Wait()

	if fk.getCalls[vaultKey] != 1 {
		t.Fatalf("expected exactly 1 OS Keychain load under concurrent startup reads, got %d", fk.getCalls[vaultKey])
	}
}

func TestKeychainSecretsReservedKeyAndPrefixIsolation(t *testing.T) {
	fk := newFakeKeychain()
	sA := newKeychainSecretsWithBackend("devA", fk)
	sB := newKeychainSecretsWithBackend("devB", fk)

	if err := sA.Set(vaultKey, "bad"); !errors.Is(err, errReservedSecretKey) {
		t.Fatalf("reserved key Set error = %v, want errReservedSecretKey", err)
	}
	if _, err := sA.Get(""); !errors.Is(err, errReservedSecretKey) {
		t.Fatalf("empty key Get error = %v, want errReservedSecretKey", err)
	}
	if err := sA.Set("sync_refresh_token", "tokA"); err != nil {
		t.Fatalf("sA Set: %v", err)
	}
	if err := sB.Set("sync_refresh_token", "tokB"); err != nil {
		t.Fatalf("sB Set: %v", err)
	}
	if v, _ := sA.Get("sync_refresh_token"); v != "tokA" {
		t.Fatalf("sA Get = %q, want tokA", v)
	}
	if v, _ := sB.Get("sync_refresh_token"); v != "tokB" {
		t.Fatalf("sB Get = %q, want tokB", v)
	}
}

func TestKeychainSecretsFailedLegacyDeleteRetriesOnDeleteNoResurrection(t *testing.T) {
	fk := newFakeKeychain()
	fk.data["ai_api_key:openai"] = []byte("sk-old")
	delErr := errors.New("keychain delete temporarily refused")
	fk.deleteErr["ai_api_key:openai"] = delErr

	s := newKeychainSecretsWithBackend("", fk)
	// First Get migrates into vault_v1, but legacy delete fails -> legacyChecked must stay false.
	if v, err := s.Get("ai_api_key:openai"); err != nil || v != "sk-old" {
		t.Fatalf("Get migrate = (%q, %v), want (sk-old, nil)", v, err)
	}
	// Subsequent Set also retries legacy delete and leaves legacyChecked false while delete fails.
	if err := s.Set("ai_api_key:openai", "sk-new"); err != nil {
		t.Fatalf("Set = %v", err)
	}
	// Delete MUST retry legacy deletion and surface the error instead of returning nil with legacy secret still on disk.
	if err := s.Delete("ai_api_key:openai"); !errors.Is(err, delErr) {
		t.Fatalf("Delete error = %v, want %v", err, delErr)
	}

	// Once legacy delete succeeds, Delete removes the legacy secret and a fresh instance cannot resurrect it.
	delete(fk.deleteErr, "ai_api_key:openai")
	if err := s.Delete("ai_api_key:openai"); err != nil {
		t.Fatalf("retry Delete = %v", err)
	}
	sRestart := newKeychainSecretsWithBackend("", fk)
	if v, err := sRestart.Get("ai_api_key:openai"); err != nil || v != "" {
		t.Fatalf("post-restart Get = (%q, %v), want (\"\", nil)", v, err)
	}
}

func TestKeychainSecretsEdgeCasesUnsupportedVersionEmptyAndWriteFailure(t *testing.T) {
	t.Run("ErrUnsupported passes through untouched", func(t *testing.T) {
		fk := newFakeKeychain()
		fk.getErr[vaultKey] = errors.ErrUnsupported
		s := newKeychainSecretsWithBackend("", fk)
		if _, err := s.Get("ai_api_key:openai"); !errors.Is(err, errors.ErrUnsupported) {
			t.Fatalf("Get error = %v, want ErrUnsupported", err)
		}
	})

	t.Run("unsupported vault version refuses Set and Delete without clobbering", func(t *testing.T) {
		fk := newFakeKeychain()
		fk.data[vaultKey] = []byte(`{"v":2,"entries":{"sync_refresh_token":"future-tok"}}`)
		s := newKeychainSecretsWithBackend("", fk)
		if err := s.Set("sync_access_token", "acc"); !errors.Is(err, errCorruptVault) {
			t.Fatalf("Set wrong version = %v, want errCorruptVault", err)
		}
		if err := s.Delete("sync_refresh_token"); !errors.Is(err, errCorruptVault) {
			t.Fatalf("Delete wrong version = %v, want errCorruptVault", err)
		}
		if string(fk.data[vaultKey]) != `{"v":2,"entries":{"sync_refresh_token":"future-tok"}}` {
			t.Fatalf("wrong-version vault was modified: %s", string(fk.data[vaultKey]))
		}
	})

	t.Run("Set empty string is cached without re-probing legacy", func(t *testing.T) {
		fk := newFakeKeychain()
		s := newKeychainSecretsWithBackend("", fk)
		if err := s.Set("empty_key", ""); err != nil {
			t.Fatalf("Set empty = %v", err)
		}
		fk.getCalls = map[string]int{}
		if v, err := s.Get("empty_key"); err != nil || v != "" {
			t.Fatalf("Get empty = (%q, %v)", v, err)
		}
		if fk.getCalls["empty_key"] != 0 {
			t.Fatalf("cached empty value re-probed legacy: %v", fk.getCalls)
		}
	})

	t.Run("Set failure (e.g. MaxSecretSize) does not poison in-memory cache", func(t *testing.T) {
		fk := newFakeKeychain()
		s := newKeychainSecretsWithBackend("", fk)
		if err := s.Set("sync_refresh_token", "good-ref"); err != nil {
			t.Fatalf("initial Set = %v", err)
		}
		sizeErr := errors.New("secret exceeds MaxSecretSize")
		fk.setErr[vaultKey] = sizeErr
		if err := s.Set("ai_api_key:custom", "oversized"); !errors.Is(err, sizeErr) {
			t.Fatalf("oversized Set error = %v, want %v", err, sizeErr)
		}
		if v, err := s.Get("ai_api_key:custom"); err != nil || v != "" {
			t.Fatalf("failed Set leaked into cache: (%q, %v)", v, err)
		}
		if v, err := s.Get("sync_refresh_token"); err != nil || v != "good-ref" {
			t.Fatalf("existing cached secret lost: (%q, %v)", v, err)
		}
	})
}
