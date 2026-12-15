package notes

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"path/filepath"
	"sort"
	"testing"

	_ "github.com/mattn/go-sqlite3"
	"github.com/oklog/ulid/v2"
)

func TestExtractSummary(t *testing.T) {
	cases := []struct {
		content string
		want    string
	}{
		{"# Hello\nThis is a note", "This is a note"},
		{"Just plain text", "Just plain text"},
		{"", ""},
		{"# Title\n## Subtitle\nContent here\nMore content", "Content here More content"},
	}
	for _, tc := range cases {
		got := extractSummary(tc.content)
		if got != tc.want {
			t.Errorf("extractSummary(%q) = %q, want %q", tc.content, got, tc.want)
		}
	}
}

// openTestStore opens a fresh SQLite database migrated with the app's own
// embedded migrations.
func openTestStore(t *testing.T) *Store {
	t.Helper()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "notes.sqlitedb"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	files, err := fs.Glob(migrationsFS, "_migrations/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	for _, f := range files {
		b, err := fs.ReadFile(migrationsFS, f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(string(b)); err != nil {
			t.Fatalf("migration %s: %v", f, err)
		}
	}
	return NewStore(db)
}

// assertULIDsInCreationOrder fails unless every id is a ULID and the ids,
// listed in the order they were made, are strictly increasing: distinct, and
// sorting them gives creation order.
func assertULIDsInCreationOrder(t *testing.T, kind string, ids []string) {
	t.Helper()
	if len(ids) == 0 {
		t.Fatalf("no %s ids", kind)
	}
	for i, id := range ids {
		if _, err := ulid.ParseStrict(id); err != nil {
			t.Fatalf("%s id %q is not a ULID: %v", kind, id, err)
		}
		if i > 0 && ids[i-1] >= id {
			t.Fatalf("%s ids out of creation order or repeated: %q then %q", kind, ids[i-1], id)
		}
	}
}

// A note ID is a ULID.
func TestNewNoteID_IsAULID(t *testing.T) {
	id := newNoteID()
	if _, err := ulid.ParseStrict(id); err != nil {
		t.Errorf("note id %q is not a ULID: %v", id, err)
	}
}

// Note IDs made in a tight loop never repeat and sort in the order they were
// made.
func TestNewNoteID_UniqueAndInCreationOrder(t *testing.T) {
	ids := make([]string, 10000)
	for i := range ids {
		ids[i] = newNoteID()
	}
	assertULIDsInCreationOrder(t, "note", ids)
}

// Notes created back to back get distinct ULIDs that sort in the order they
// were created, and each is read back by its ULID.
func TestCreate_NoteIDsAreULIDsInCreationOrder(t *testing.T) {
	s := openTestStore(t)
	ctx := context.Background()
	var ids []string
	for i := range 200 {
		n, err := s.Create(ctx, "alice", fmt.Sprintf("Note %d", i), fmt.Sprintf("# Note %d\nbody", i))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, n.ID)
	}
	assertULIDsInCreationOrder(t, "note", ids)
	for _, id := range ids {
		got, err := s.Get(ctx, "alice", id)
		if err != nil || got.ID != id {
			t.Fatalf("get note %s: %+v %v", id, got, err)
		}
	}
}
