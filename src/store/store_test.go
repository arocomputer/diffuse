package store

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestDatabaseConfigurationRejectsAmbientServicesAndUnsafeTransport(t *testing.T) {
	t.Setenv("PGSERVICE", "must-not-be-read")
	t.Setenv("PGPASSFILE", "/must-not-be-read")
	t.Setenv("PGSSLCERT", "/must-not-be-read")
	t.Setenv("PGSSLKEY", "/must-not-be-read")
	if _, err := configuration("postgres://test@/test?host=/tmp/disposable-socket&sslmode=disable"); err == nil {
		t.Fatal("ambient service was accepted")
	}
	t.Setenv("PGSERVICE", "")
	config, err := configuration("postgres://test@/test?host=/tmp/disposable-socket&sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if config.ConnConfig.Host != "/tmp/disposable-socket" || config.ConnConfig.User != "test" || config.ConnConfig.Password != "" {
		t.Fatal("ambient settings altered explicit connection")
	}
	for _, address := range []string{"", "postgres://test@remote/db?sslmode=disable", "postgres://test@localhost/db?sslmode=disable", "postgres://test@remote/db?service=operator", "postgres://test@remote/db?passfile=/operator", "postgres://test@remote/db?sslmode=verify-full&sslmode=disable"} {
		if _, err := configuration(address); err == nil {
			t.Fatal("accepted unsafe database configuration")
		}
	}
}

func TestEmbeddedMigrationChecksumMatchesSQL(t *testing.T) {
	data, err := migrations.ReadFile("migrations/001.sql")
	if err != nil {
		t.Fatal(err)
	}
	checksum, err := migrations.ReadFile("migrations/001.sha256")
	if err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256(data)
	if strings.TrimSpace(string(checksum)) != hex.EncodeToString(hash[:]) {
		t.Fatal("migration checksum is stale")
	}
}
