// Package store persists pinned reviews and fenced execution leases in PostgreSQL.
package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrConflict = errors.New("review generation or idempotency conflict")
	ErrLease    = errors.New("review lease is absent, expired or superseded")
	ErrNotFound = errors.New("review not found")
)

// Store owns a bounded pool. Open does not apply migrations implicitly.
type Store struct{ pool *pgxpool.Pool }

// Open accepts an explicit PostgreSQL URL, never ambient PG credentials/services.
// TLS verifies system roots; plaintext is allowed only on Unix sockets/literal loopback.
func Open(ctx context.Context, address string) (*Store, error) {
	config, err := configuration(address)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("cannot open review database")
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("cannot connect to review database")
	}
	return &Store{pool: pool}, nil
}

// configuration bounds URL options and suppresses ambient passfiles/client keys.
func configuration(address string) (*pgxpool.Config, error) {
	if os.Getenv("PGSERVICE") != "" {
		return nil, fmt.Errorf("ambient PGSERVICE is unsupported; unset it before opening the review database")
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") || u.User == nil || u.Fragment != "" || u.Opaque != "" {
		return nil, fmt.Errorf("database requires an explicit PostgreSQL URL")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return nil, fmt.Errorf("invalid database URL options")
	}
	for key, values := range query {
		if (key != "host" && key != "sslmode") || len(values) != 1 {
			return nil, fmt.Errorf("unsupported or repeated database URL option")
		}
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	if socket := query.Get("host"); socket != "" {
		if host != "" || !filepath.IsAbs(socket) {
			return nil, fmt.Errorf("database host option must be an absolute Unix socket directory")
		}
		host = socket
	}
	user, database := u.User.Username(), strings.TrimPrefix(u.Path, "/")
	if host == "" || user == "" || database == "" || strings.ContainsAny(host, ",\x00") || strings.Contains(database, "/") {
		return nil, fmt.Errorf("database host, user and database must be explicit")
	}
	mode := query.Get("sslmode")
	if mode == "" {
		mode = "verify-full"
	}
	local := filepath.IsAbs(host)
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		local = true
	}
	if mode != "verify-full" && (mode != "disable" || !local) {
		return nil, fmt.Errorf("database TLS verification is required except on local sockets/literal loopback")
	}
	password, _ := u.User.Password()
	quote := func(value string) string {
		return "'" + strings.NewReplacer("\\", "\\\\", "'", "\\'").Replace(value) + "'"
	}
	dsn := "host=" + quote(host) + " port=" + quote(port) + " user=" + quote(user) + " password=" + quote(password) + " dbname=" + quote(database) + " sslmode=" + quote(mode) + " servicefile=" + quote(os.DevNull) + " passfile=" + quote(os.DevNull) + " sslcertmode=disable sslcert='' sslkey='' sslrootcert=system sslpassword='' sslsni=1 sslnegotiation=postgres channel_binding=prefer require_auth='' min_protocol_version=3.0 max_protocol_version=3.0 options='' target_session_attrs=any connect_timeout=5"
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("invalid database connection configuration")
	}
	config.MaxConns, config.MinConns = 4, 0
	config.ConnConfig.RuntimeParams = map[string]string{"application_name": "diffuse", "timezone": "UTC"}
	return config, nil
}

// Close releases the pool; it never drops application data.
func (s *Store) Close() { s.pool.Close() }

// identifier generates opaque job/lease IDs without sequence disclosure.
func identifier() string {
	var value [16]byte
	rand.Read(value[:])
	return hex.EncodeToString(value[:])
}

// validID limits SQL lookup handles to canonical opaque IDs.
func validID(value string) bool {
	if len(value) != 32 || strings.ToLower(value) != value {
		return false
	}
	_, err := hex.DecodeString(value)
	return err == nil
}

// validName bounds operator scope and delivery identifiers without control bytes.
func validName(value string, limit int) bool {
	return value != "" && utf8.ValidString(value) && len(value) <= limit && strings.IndexFunc(value, unicode.IsControl) < 0
}
