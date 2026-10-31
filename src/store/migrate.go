package store

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"fmt"
	"strings"
)

//go:embed migrations/*.sql migrations/*.sha256
var migrations embed.FS

// Migrate applies append-only checksummed SQL under one transactional advisory lock.
// Missing/changed/unknown migration versions fail closed, including after upgrades.
func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("cannot begin database migration")
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(6842784250123)`); err != nil {
		return fmt.Errorf("cannot lock database migration")
	}
	if _, err := tx.Exec(ctx, `CREATE SCHEMA IF NOT EXISTS diffuse; CREATE TABLE IF NOT EXISTS diffuse.migrations (version integer PRIMARY KEY CHECK(version > 0), checksum text NOT NULL, applied_at timestamptz NOT NULL DEFAULT clock_timestamp())`); err != nil {
		return fmt.Errorf("cannot initialize migration ledger")
	}
	rows, err := tx.Query(ctx, `SELECT version, checksum FROM diffuse.migrations ORDER BY version`)
	if err != nil {
		return fmt.Errorf("cannot read migration ledger")
	}
	applied := map[int]string{}
	for rows.Next() {
		var version int
		var checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			rows.Close()
			return fmt.Errorf("invalid migration ledger")
		}
		applied[version] = checksum
	}
	rows.Close()
	if rows.Err() != nil {
		return fmt.Errorf("cannot read migration ledger")
	}
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	version := 0
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version++
		if entry.Name() != fmt.Sprintf("%03d.sql", version) {
			return fmt.Errorf("migration sequence is not contiguous")
		}
		data, err := migrations.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return err
		}
		expected, err := migrations.ReadFile(fmt.Sprintf("migrations/%03d.sha256", version))
		if err != nil {
			return fmt.Errorf("migration checksum missing")
		}
		hash := sha256.Sum256(data)
		checksum := hex.EncodeToString(hash[:])
		if strings.TrimSpace(string(expected)) != checksum {
			return fmt.Errorf("migration %d checksum mismatch", version)
		}
		if recorded, ok := applied[version]; ok {
			if recorded != checksum {
				return fmt.Errorf("applied migration %d was changed", version)
			}
			continue
		}
		if len(applied) >= version {
			return fmt.Errorf("migration ledger has a gap")
		}
		if _, err := tx.Exec(ctx, string(data)); err != nil {
			return fmt.Errorf("migration %d failed", version)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO diffuse.migrations(version, checksum) VALUES ($1,$2)`, version, checksum); err != nil {
			return fmt.Errorf("cannot record migration %d", version)
		}
	}
	for appliedVersion := range applied {
		if appliedVersion > version {
			return fmt.Errorf("database schema is newer than this binary")
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("cannot commit database migration")
	}
	return nil
}
