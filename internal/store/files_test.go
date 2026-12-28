package store

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// The migration's function and FileKeys must agree, or a file could be deleted while a page or message shows it.
func TestFileKeysMatchTheDatabase(t *testing.T) {
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	raw, err := migrationsFS.ReadFile("migrations/016_file_refs.sql")
	if err != nil {
		t.Fatal(err)
	}
	fn, _, _ := strings.Cut(string(raw), "-- They answer")
	if _, err := tx.Exec(ctx, fn); err != nil {
		t.Fatal(err)
	}
	sha := strings.Repeat("0123456789abcdef", 4)
	for text, n := range map[string]int{"": 0, "nothing abcdef012345": 0, sha: 1, "x/uploads/abcdef012345/a.txt": 1, "/api/blobs/" + sha + ") " + sha[1:] + "a/": 2} {
		got, err := queryStrings(ctx, tx, `SELECT unnest(chaski_file_keys($1))`, text)
		if err != nil {
			t.Fatal(err)
		}
		want := FileKeys(text)
		slices.Sort(got)
		slices.Sort(want)
		if want = slices.Compact(want); !slices.Equal(got, want) || len(got) != n {
			t.Fatalf("%q: database %v, Go %v, want %d", text, got, want, n)
		}
	}
}
