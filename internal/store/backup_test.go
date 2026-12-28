package store

import (
	"os"
	"regexp"
	"slices"
	"testing"
)

// A table missing from backupTables would silently be left out of every backup.
func TestBackupTablesAreComplete(t *testing.T) {
	names, err := migrationNames()
	if err != nil {
		t.Fatal(err)
	}
	create := regexp.MustCompile(`(?i)CREATE TABLE (?:IF NOT EXISTS )?(\w+)`)
	var found []string
	for _, n := range names {
		raw, err := os.ReadFile("migrations/" + n)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range create.FindAllStringSubmatch(string(raw), -1) {
			found = append(found, m[1])
		}
	}
	want := slices.Clone(backupTables)
	slices.Sort(want)
	slices.Sort(found)
	if !slices.Equal(found, want) {
		t.Errorf("migrations create %v, backups have %v", found, want)
	}
}
