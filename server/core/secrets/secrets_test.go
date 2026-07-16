package secrets

import (
	"os"
	"path/filepath"
	"testing"
)

// TestResolveAll_ReadsFileIntoEnv is the happy path: set
// <X>_FILE to a real file path; <X> is unset → after ResolveAll,
// <X> equals the file's contents (newline-trimmed).
func TestResolveAll_ReadsFileIntoEnv(t *testing.T) {
	// Write a secret file to a temp path.
	dir := t.TempDir()
	secretPath := filepath.Join(dir, "my_secret")
	if err := os.WriteFile(secretPath, []byte("s3cr3t\n"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}

	// Set the _FILE var; <X> unset → should be filled.
	const envKey = "ALPHAHUNTER_TEST_RESOLVE_HAPPY"
	if err := os.Unsetenv(envKey); err != nil {
		t.Fatalf("unset %s: %v", envKey, err)
	}
	if err := os.Setenv(envKey+"_FILE", secretPath); err != nil {
		t.Fatalf("set %s_FILE: %v", envKey, err)
	}
	t.Cleanup(func() {
		_ = os.Unsetenv(envKey + "_FILE")
		_ = os.Unsetenv(envKey)
	})

	ResolveAll(nil)

	got, ok := os.LookupEnv(envKey)
	if !ok {
		t.Fatalf("%s not set after ResolveAll", envKey)
	}
	if got != "s3cr3t" {
		t.Errorf("%s = %q, want %q (newline should be stripped)", envKey, got, "s3cr3t")
	}
}

// TestResolveAll_DoesNotOverwriteAlreadySetEnv is the
// idempotency contract: if <X> is already set (e.g. by
// .env or docker compose environment:), ResolveAll must
// not overwrite it. This lets dev mode (env-based) and
// production mode (secret-file-based) coexist on the same
// binary without one stomping the other.
func TestResolveAll_DoesNotOverwriteAlreadySetEnv(t *testing.T) {
	dir := t.TempDir()
	secretPath := filepath.Join(dir, "my_secret")
	if err := os.WriteFile(secretPath, []byte("file_value\n"), 0o600); err != nil {
		t.Fatalf("write secret: %v", err)
	}

	const envKey = "ALPHAHUNTER_TEST_RESOLVE_PRESERVE"
	t.Cleanup(func() { _ = os.Unsetenv(envKey) })

	// <X> already set, <X>_FILE also set → <X> must NOT be overwritten.
	if err := os.Setenv(envKey, "explicit_value"); err != nil {
		t.Fatalf("set %s: %v", envKey, err)
	}
	if err := os.Setenv(envKey+"_FILE", secretPath); err != nil {
		t.Fatalf("set %s_FILE: %v", envKey, err)
	}
	t.Cleanup(func() { _ = os.Unsetenv(envKey + "_FILE") })

	ResolveAll(nil)

	if got := os.Getenv(envKey); got != "explicit_value" {
		t.Errorf("%s = %q, want %q (must not overwrite)", envKey, got, "explicit_value")
	}
}

// TestResolveAll_EmptyFilePathIgnored: <X>_FILE set to ""
// should be a no-op (not a panic, not an overwrite).
func TestResolveAll_EmptyFilePathIgnored(t *testing.T) {
	const envKey = "ALPHAHUNTER_TEST_RESOLVE_EMPTY"
	t.Cleanup(func() {
		_ = os.Unsetenv(envKey)
		_ = os.Unsetenv(envKey + "_FILE")
	})
	if err := os.Setenv(envKey+"_FILE", ""); err != nil {
		t.Fatalf("set %s_FILE: %v", envKey, err)
	}

	ResolveAll(nil)

	if _, present := os.LookupEnv(envKey); present {
		t.Errorf("%s should not be set when <X>_FILE is empty", envKey)
	}
}

// TestResolveAll_MissingFileDoesNotPanic: <X>_FILE points to
// a non-existent file. ResolveAll should log a warning and
// move on — never crash the boot path.
func TestResolveAll_MissingFileDoesNotPanic(t *testing.T) {
	const envKey = "ALPHAHUNTER_TEST_RESOLVE_MISSING"
	t.Cleanup(func() {
		_ = os.Unsetenv(envKey)
		_ = os.Unsetenv(envKey + "_FILE")
	})
	if err := os.Setenv(envKey+"_FILE", "/nonexistent/path/secret"); err != nil {
		t.Fatalf("set %s_FILE: %v", envKey, err)
	}

	// If ResolveAll panics, the test fails.
	ResolveAll(nil)

	if _, present := os.LookupEnv(envKey); present {
		t.Errorf("%s should not be set when file is missing", envKey)
	}
}

// TestResolveAll_MultipleSecretsAtOnce verifies a full
// docker-style env block (3 secrets, 1 explicit env override,
// 1 missing file) gets the expected results in one pass.
func TestResolveAll_MultipleSecretsAtOnce(t *testing.T) {
	dir := t.TempDir()
	paths := map[string]string{
		"MYSQL_ROOT_PASSWORD":    filepath.Join(dir, "mysql_root"),
		"MYSQL_PASSWORD":         filepath.Join(dir, "mysql_user"),
		"GRAFANA_ADMIN_PASSWORD": filepath.Join(dir, "grafana"),
	}
	contents := map[string]string{
		"MYSQL_ROOT_PASSWORD":    "rootpass",
		"MYSQL_PASSWORD":         "userpass",
		"GRAFANA_ADMIN_PASSWORD": "grafanapass",
	}
	for k, p := range paths {
		if err := os.WriteFile(p, []byte(contents[k]+"\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", k, err)
		}
		if err := os.Setenv(k+"_FILE", p); err != nil {
			t.Fatalf("set %s_FILE: %v", k, err)
		}
		t.Cleanup(func() { _ = os.Unsetenv(k + "_FILE") })
	}
	t.Cleanup(func() {
		for k := range contents {
			_ = os.Unsetenv(k)
		}
	})

	// One explicit env override that should win over the file.
	_ = os.Setenv("REDIS_PASSWORD", "explicit_redis")
	t.Cleanup(func() { _ = os.Unsetenv("REDIS_PASSWORD") })

	// One missing-file case.
	_ = os.Setenv("MISSING_SECRET_FILE", "/nope/secret")
	t.Cleanup(func() { _ = os.Unsetenv("MISSING_SECRET_FILE") })

	ResolveAll(nil)

	for k, want := range contents {
		if got := os.Getenv(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if got := os.Getenv("REDIS_PASSWORD"); got != "explicit_redis" {
		t.Errorf("REDIS_PASSWORD = %q, want %q (explicit should win over no file)", got, "explicit_redis")
	}
	if _, present := os.LookupEnv("MISSING_SECRET"); present {
		t.Error("MISSING_SECRET should not be set (file was missing)")
	}
}
