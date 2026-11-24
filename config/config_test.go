package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPostgresDSNPrecedence(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.json")
	os.WriteFile(cfgPath, []byte(`{"database":{"host":"10.1.2.3","port":6000,"user":"u","password":"p","dbname":"d","sslmode":"require"}}`), 0o644)
	t.Setenv("ARTEX_CONFIG", cfgPath)

	// no env DSN → built from config file fields
	t.Setenv("ARTEX_PG_DSN", "")
	got, _, err := PostgresDSN()
	want := "postgres://u:p@10.1.2.3:6000/d?sslmode=require"
	if err != nil || got != want {
		t.Fatalf("from file: got %q err %v want %q", got, err, want)
	}

	// env wins over config file
	t.Setenv("ARTEX_PG_DSN", "postgres://envwins/x")
	if got, _, err := PostgresDSN(); err != nil || got != "postgres://envwins/x" {
		t.Fatalf("env should win, got %q err %v", got, err)
	}

	// no env, no file → error (no built-in default)
	t.Setenv("ARTEX_PG_DSN", "")
	t.Setenv("ARTEX_CONFIG", filepath.Join(dir, "nope.json"))
	if got, _, err := PostgresDSN(); err == nil {
		t.Fatalf("missing config should error, got %q", got)
	}

	// full dsn in config file is used verbatim
	os.WriteFile(cfgPath, []byte(`{"database":{"dsn":"postgres://full/dsn"}}`), 0o644)
	t.Setenv("ARTEX_CONFIG", cfgPath)
	if got, _, err := PostgresDSN(); err != nil || got != "postgres://full/dsn" {
		t.Fatalf("file dsn verbatim, got %q err %v", got, err)
	}

	// component env vars override config file and URL-escape password
	t.Setenv("ARTEX_PG_HOST", "postgres")
	t.Setenv("ARTEX_PG_PORT", "5432")
	t.Setenv("ARTEX_PG_USER", "artex")
	t.Setenv("ARTEX_PG_PASSWORD", "p@ss#word/1")
	t.Setenv("ARTEX_PG_DBNAME", "artex")
	t.Setenv("ARTEX_PG_SSLMODE", "disable")
	got, _, err = PostgresDSN()
	wantEnv := "postgres://artex:p%40ss%23word%2F1@postgres:5432/artex?sslmode=disable"
	if err != nil || got != wantEnv {
		t.Fatalf("from env fields: got %q err %v want %q", got, err, wantEnv)
	}
}

func TestKeyDirOverride(t *testing.T) {
	t.Setenv("ARTEX_KEY_DIR", "/tmp/artex-keys")
	if got := KeyDir(); got != "/tmp/artex-keys" {
		t.Fatalf("KeyDir()=%q, want /tmp/artex-keys", got)
	}
	t.Setenv("ARTEX_KEY_DIR", "")
	if got := KeyDir(); got == "" {
		t.Fatal("KeyDir() fallback should not be empty")
	}
}
