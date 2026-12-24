// Package storetest gives each test its own empty database.
package storetest

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	"chaski/internal/store"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Create makes an empty database on the server at base. The returned function drops it.
func Create(ctx context.Context, base string) (*store.Store, func(), error) {
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		return nil, nil, fmt.Errorf("connect to the test server: %w", err)
	}
	name := "chaski_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		return nil, nil, fmt.Errorf("create test database: %w", err)
	}
	drop := func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+name+" WITH (FORCE)")
		_ = admin.Close(context.Background())
	}
	u, err := url.Parse(base)
	if err != nil {
		drop()
		return nil, nil, err
	}
	u.Path = "/" + name
	st, err := store.New(ctx, u.String())
	if err != nil {
		drop()
		return nil, nil, fmt.Errorf("open test database: %w", err)
	}
	return st, func() { st.Close(); drop() }, nil
}

// New gives a test a database on the server at TEST_DATABASE_URL and drops it when the test ends. DATABASE_URL is
// deliberately ignored, so tests never write to a real installation.
func New(t testing.TB) *store.Store {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	st, drop, err := Create(context.Background(), base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(drop)
	return st
}
