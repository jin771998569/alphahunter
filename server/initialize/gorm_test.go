package initialize

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	goMysql "github.com/go-sql-driver/mysql"
	"go.uber.org/zap"

	"alphahunter/global"
)

// TestMain wires up a no-op logger so ensureDatabase's log.Info
// call doesn't nil-deref. We don't read config / start the full
// app here — just enough for the unit tests under this package.
func TestMain(m *testing.M) {
	global.AH_LOG = zap.NewNop()
	os.Exit(m.Run())
}

// dsnForTest returns a DSN that targets a throwaway DB on the local
// MySQL server. Skips the test if MySQL isn't reachable so the
// integration layer doesn't break `go test ./...` in CI.
func dsnForTest(t *testing.T) string {
	t.Helper()
	host := os.Getenv("ALPHAHUNTER_TEST_MYSQL_HOST")
	if host == "" {
		host = "127.0.0.1:3306"
	}
	user := os.Getenv("ALPHAHUNTER_TEST_MYSQL_USER")
	if user == "" {
		user = "root"
	}
	pass := os.Getenv("ALPHAHUNTER_TEST_MYSQL_PASS")
	if pass == "" {
		pass = "smurf"
	}
	return user + ":" + pass + "@tcp(" + host + ")/alphahunter_test_init?charset=utf8mb4&parseTime=True&loc=Local"
}

func ensureServerReachable(t *testing.T, dsn string) {
	t.Helper()
	cfg, err := goMysql.ParseDSN(dsn)
	if err != nil {
		t.Skipf("dsn parse failed: %v", err)
	}
	cfg.DBName = ""
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Skipf("mysql unreachable: %v", err)
	}
	defer conn.Close()
	if err := conn.Ping(); err != nil {
		t.Skipf("mysql ping failed: %v", err)
	}
}

func TestEnsureDatabase_CreatesWhenMissing(t *testing.T) {
	dsn := dsnForTest(t)
	ensureServerReachable(t, dsn)

	// Drop first to ensure clean slate. Use a fresh DB name so we
	// don't nuke anything that matters.
	cfg, _ := goMysql.ParseDSN(dsn)
	dbName := cfg.DBName
	t.Cleanup(func() {
		// Always drop the throwaway DB at the end. We rebuild the
		// DSN each time so we don't accidentally mutate cfg across
		// tests / closures.
		bootstrapCfg, _ := goMysql.ParseDSN(dsn)
		bootstrapCfg.DBName = ""
		conn, err := sql.Open("mysql", bootstrapCfg.FormatDSN())
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Exec("DROP DATABASE IF EXISTS `" + dbName + "`")
	})

	// Ensure it does NOT exist beforehand.
	{
		cfg.DBName = ""
		conn, err := sql.Open("mysql", cfg.FormatDSN())
		if err != nil {
			t.Fatalf("open bootstrap: %v", err)
		}
		_, _ = conn.Exec("DROP DATABASE IF EXISTS `" + dbName + "`")
		conn.Close()
	}

	// The actual call under test.
	if err := ensureDatabase(dsn); err != nil {
		t.Fatalf("ensureDatabase: %v", err)
	}

	// Verify the DB now exists.
	cfg.DBName = ""
	conn, err := sql.Open("mysql", cfg.FormatDSN())
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer conn.Close()
	var name string
	// SHOW DATABASES doesn't accept placeholders, so inline the
	// already-quoted identifier. We've already validated dbName is
	// sane (it came from our own config), so this is safe.
	if err := conn.QueryRow("SHOW DATABASES LIKE '" + dbName + "'").Scan(&name); err != nil {
		t.Fatalf("verify db existence: %v", err)
	}
	if name != dbName {
		t.Fatalf("expected db %q, got %q", dbName, name)
	}
}

func TestEnsureDatabase_IdempotentOnExisting(t *testing.T) {
	dsn := dsnForTest(t)
	ensureServerReachable(t, dsn)

	// First call creates.
	if err := ensureDatabase(dsn); err != nil {
		t.Fatalf("first call: %v", err)
	}
	t.Cleanup(func() {
		bootstrapCfg, _ := goMysql.ParseDSN(dsn)
		bootstrapCfg.DBName = ""
		conn, err := sql.Open("mysql", bootstrapCfg.FormatDSN())
		if err != nil {
			return
		}
		defer conn.Close()
		_, _ = conn.Exec("DROP DATABASE IF EXISTS `" + bootstrapCfg.DBName + "`")
	})

	// Second call is a no-op (no error, no destructive change).
	if err := ensureDatabase(dsn); err != nil {
		t.Fatalf("second call (idempotent): %v", err)
	}
}

func TestEnsureDatabase_BadDSN(t *testing.T) {
	err := ensureDatabase("not a valid dsn")
	if err == nil {
		t.Fatal("expected error for bad DSN")
	}
	if !strings.Contains(err.Error(), "parse dsn") {
		t.Fatalf("error should mention parse failure, got: %v", err)
	}
}

func TestEnsureDatabase_DSNWithoutDBName(t *testing.T) {
	// Strip the dbname to verify the error path.
	cfg, err := goMysql.ParseDSN("root:smurf@tcp(127.0.0.1:3306)/?charset=utf8mb4")
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if cfg.DBName != "" {
		t.Fatalf("expected empty DBName, got %q", cfg.DBName)
	}
	err = ensureDatabase(cfg.FormatDSN())
	if err == nil {
		t.Fatal("expected error for empty DBName")
	}
}