package config

import (
	"testing"

	"github.com/jackc/pgx/v5"
)

func clearDatabaseEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"DATABASE_URL", "POSTGRES_HOST", "POSTGRES_PORT", "POSTGRES_DB", "POSTGRES_USER", "POSTGRES_PASSWORD", "POSTGRES_SSLMODE"} {
		t.Setenv(key, "")
	}
}

func TestDatabaseDefaults(t *testing.T) {
	clearDatabaseEnv(t)
	t.Setenv("POSTGRES_PASSWORD", "local-test-password")
	dsn, err := DatabaseDSN()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("could not parse database configuration")
	}
	if cfg.Host != "127.0.0.1" || cfg.Port != 5432 || cfg.Database != "aniseyra" || cfg.User != "aniseyra" || cfg.Password != "local-test-password" || cfg.TLSConfig != nil {
		t.Fatal("unexpected default database settings")
	}
}

func TestDatabaseSpecialCharacters(t *testing.T) {
	clearDatabaseEnv(t)
	t.Setenv("POSTGRES_HOST", "::1")
	t.Setenv("POSTGRES_PORT", "5433")
	t.Setenv("POSTGRES_USER", "user@name")
	t.Setenv("POSTGRES_DB", "db/name ?#+")
	password := "p@ss:/?#%+$&= unicode пароль"
	t.Setenv("POSTGRES_PASSWORD", password)
	t.Setenv("POSTGRES_SSLMODE", "disable")
	dsn, err := DatabaseDSN()
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("could not parse escaped database configuration")
	}
	if cfg.Host != "::1" || cfg.Port != 5433 || cfg.Database != "db/name ?#+" || cfg.User != "user@name" || cfg.Password != password {
		t.Fatal("database settings did not round-trip")
	}
}

func TestDatabaseURLOverride(t *testing.T) {
	clearDatabaseEnv(t)
	const override = "postgres://existing:example@postgres:5432/db?sslmode=require"
	t.Setenv("DATABASE_URL", override)
	t.Setenv("POSTGRES_PORT", "invalid")
	dsn, err := DatabaseDSN()
	if err != nil || dsn != override {
		t.Fatal("explicit DATABASE_URL must take precedence")
	}
}

func TestDatabaseInvalidSettings(t *testing.T) {
	for _, test := range []struct {
		name, key, value string
	}{
		{"missing password", "POSTGRES_PASSWORD", ""},
		{"invalid port", "POSTGRES_PORT", "65536"},
		{"invalid host", "POSTGRES_HOST", "localhost:5432"},
		{"invalid TLS mode", "POSTGRES_SSLMODE", "invalid"},
	} {
		t.Run(test.name, func(t *testing.T) {
			clearDatabaseEnv(t)
			t.Setenv("POSTGRES_PASSWORD", "test")
			t.Setenv(test.key, test.value)
			if _, err := DatabaseDSN(); err == nil {
				t.Fatal("invalid configuration was accepted")
			}
		})
	}
}
