package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mattparadis/viewfinder/internal/media"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newStore(t *testing.T) (*Store, *clock) {
	t.Helper()
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := &clock{t: time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)}
	s.SetClock(c.now)
	return s, c
}

func add(t *testing.T, s *Store, name, content string) Meta {
	t.Helper()
	m, err := s.Add(Meta{Filename: name, Project: "proj", Host: "box"}, strings.NewReader(content), 0)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestAddAndGet(t *testing.T) {
	s, _ := newStore(t)
	m, err := s.Add(Meta{Filename: "notes.md", Title: "Le note", Note: "una nota", Project: "proj", Host: "box"},
		strings.NewReader("# ciao\n"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if !ValidID(m.ID) {
		t.Fatalf("bad id %q", m.ID)
	}
	if !strings.HasPrefix(m.ID, "20261215-120000-") {
		t.Errorf("id %q does not start with the creation time", m.ID)
	}
	if m.Size != 7 || m.Filename != "notes.md" || m.Kind() != media.Markdown {
		t.Errorf("unexpected meta %+v", m)
	}
	got, err := s.Get(m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Le note" || got.Note != "una nota" || got.Project != "proj" || got.Host != "box" || !got.CreatedAt.Equal(m.CreatedAt) {
		t.Errorf("Get = %+v, want %+v", got, m)
	}
	data, err := os.ReadFile(s.Path(got))
	if err != nil || string(data) != "# ciao\n" {
		t.Errorf("file content %q, %v", data, err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir(), m.ID, "meta.json")); err != nil {
		t.Error(err)
	}
}

func TestTitleDefaultsToFilename(t *testing.T) {
	s, _ := newStore(t)
	m := add(t, s, "respiro.mp4", "x")
	if m.Title != "respiro.mp4" {
		t.Errorf("title = %q", m.Title)
	}
}

func TestListNewestFirst(t *testing.T) {
	s, c := newStore(t)
	a := add(t, s, "a.txt", "a")
	c.t = c.t.Add(time.Minute)
	b := add(t, s, "b.txt", "b")
	c.t = c.t.Add(time.Millisecond) // same second as b: order must still follow time
	d := add(t, s, "c.txt", "c")

	items, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range items {
		ids = append(ids, m.ID)
	}
	want := []string{d.ID, b.ID, a.ID}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Errorf("List order = %v, want %v", ids, want)
	}
	latest, err := s.Latest()
	if err != nil || latest.ID != d.ID {
		t.Errorf("Latest = %v, %v", latest.ID, err)
	}
}

func TestListIgnoresJunk(t *testing.T) {
	s, _ := newStore(t)
	add(t, s, "a.txt", "a")
	os.Mkdir(filepath.Join(s.Dir(), "not-an-item"), 0o755)
	os.Mkdir(filepath.Join(s.Dir(), "20261215-120000-ffff"), 0o755) // no meta.json
	items, err := s.List()
	if err != nil || len(items) != 1 {
		t.Errorf("List = %d items, %v", len(items), err)
	}
}

func TestDelete(t *testing.T) {
	s, _ := newStore(t)
	a := add(t, s, "a.txt", "a")
	b := add(t, s, "b.txt", "b")
	removed, err := s.Delete(a.ID, "20990101-000000-0000", "../etc")
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0].ID != a.ID {
		t.Errorf("removed = %+v", removed)
	}
	if _, err := s.Get(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get deleted = %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir(), a.ID)); !os.IsNotExist(err) {
		t.Errorf("directory still there: %v", err)
	}
	items, _ := s.List()
	if len(items) != 1 || items[0].ID != b.ID {
		t.Errorf("List after delete = %+v", items)
	}
}

func TestGetRejectsBadIDs(t *testing.T) {
	s, _ := newStore(t)
	for _, id := range []string{"", "..", "../x", "20261215-120000-zzzz", ".tmp"} {
		if _, err := s.Get(id); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q) = %v", id, err)
		}
	}
}

func TestTooLarge(t *testing.T) {
	s, _ := newStore(t)
	_, err := s.Add(Meta{Filename: "big.bin"}, strings.NewReader("0123456789"), 5)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.Add(Meta{Filename: "ok.bin"}, strings.NewReader("01234"), 5); err != nil {
		t.Fatalf("exactly at limit: %v", err)
	}
	items, _ := s.List()
	if len(items) != 1 {
		t.Errorf("items = %d", len(items))
	}
	tmp, _ := os.ReadDir(filepath.Join(s.Dir(), ".tmp"))
	if len(tmp) != 0 {
		t.Errorf("leftovers in .tmp: %v", tmp)
	}
}

func TestStageAbortLeavesNothing(t *testing.T) {
	s, _ := newStore(t)
	st, err := s.Stage("x.txt", strings.NewReader("x"), 0)
	if err != nil {
		t.Fatal(err)
	}
	if items, _ := s.List(); len(items) != 0 {
		t.Error("staged item is visible before commit")
	}
	st.Abort()
	tmp, _ := os.ReadDir(filepath.Join(s.Dir(), ".tmp"))
	if len(tmp) != 0 {
		t.Errorf("leftovers in .tmp: %v", tmp)
	}
}

func TestExpire(t *testing.T) {
	s, c := newStore(t)
	start := c.t
	old := add(t, s, "old.txt", "o")
	c.t = start.Add(5 * 24 * time.Hour)
	mid := add(t, s, "mid.txt", "m")
	c.t = start.Add(8 * 24 * time.Hour)
	fresh := add(t, s, "new.txt", "n")

	removed, err := s.Expire(7 * 24 * time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0].ID != old.ID {
		t.Errorf("removed = %+v", removed)
	}
	items, _ := s.List()
	if len(items) != 2 || items[0].ID != fresh.ID || items[1].ID != mid.ID {
		t.Errorf("left = %+v", items)
	}

	if removed, _ := s.Expire(0); len(removed) != 0 {
		t.Error("keep 0 must disable expiry")
	}
}

func TestPrune(t *testing.T) {
	s, c := newStore(t)
	start := c.t
	add(t, s, "a.txt", "aaaa")
	c.t = start.Add(36 * time.Hour)
	add(t, s, "b.txt", "bb")
	c.t = start.Add(4 * 24 * time.Hour)
	keep := add(t, s, "c.txt", "c")

	cutoff := c.t.Add(-2 * 24 * time.Hour) // prune -d 2
	dry, err := s.Prune(cutoff, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(dry) != 2 || Summarize(dry).Bytes != 6 {
		t.Errorf("dry run = %d items, %d bytes", len(dry), Summarize(dry).Bytes)
	}
	if items, _ := s.List(); len(items) != 3 {
		t.Fatalf("dry run deleted something: %d left", len(items))
	}

	removed, err := s.Prune(cutoff, false)
	if err != nil || len(removed) != 2 {
		t.Fatalf("prune = %d, %v", len(removed), err)
	}
	items, _ := s.List()
	if len(items) != 1 || items[0].ID != keep.ID {
		t.Errorf("left = %+v", items)
	}

	// Without -d: everything up to now.
	if removed, _ := s.Prune(c.t, false); len(removed) != 1 {
		t.Errorf("prune all removed %d", len(removed))
	}
}

func TestMarkViewed(t *testing.T) {
	s, c := newStore(t)
	m := add(t, s, "a.png", "\x89PNG")
	if m.ViewedAt != nil {
		t.Fatal("new item already viewed")
	}
	c.t = c.t.Add(time.Minute)
	first := c.t
	if err := s.MarkViewed(m.ID); err != nil {
		t.Fatal(err)
	}
	c.t = c.t.Add(time.Minute)
	s.MarkViewed(m.ID)
	got, _ := s.Get(m.ID)
	if got.ViewedAt == nil || !got.ViewedAt.Equal(first) {
		t.Errorf("viewed_at = %v, want %v", got.ViewedAt, first)
	}
}

func TestStats(t *testing.T) {
	s, c := newStore(t)
	first := add(t, s, "a.png", "\x89PNG1234")
	c.t = c.t.Add(time.Second)
	add(t, s, "b.png", "\x89PNG")
	c.t = c.t.Add(time.Second)
	last := add(t, s, "c.go", "package c\n")

	st, err := s.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if st.Count != 3 || st.Bytes != 8+4+10 {
		t.Errorf("count %d bytes %d", st.Count, st.Bytes)
	}
	if st.Oldest.ID != first.ID || st.Newest.ID != last.ID {
		t.Errorf("oldest %s newest %s", st.Oldest.ID, st.Newest.ID)
	}
	want := []KindStats{{media.Image, 2, 12}, {media.Code, 1, 10}}
	if len(st.Kinds) != len(want) {
		t.Fatalf("kinds = %+v", st.Kinds)
	}
	for i := range want {
		if st.Kinds[i] != want[i] {
			t.Errorf("kinds[%d] = %+v, want %+v", i, st.Kinds[i], want[i])
		}
	}
}

func TestOpenCleansTmp(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, ".tmp", "up-123"), 0o755)
	if _, err := Open(dir); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Join(dir, ".tmp")); len(left) != 0 {
		t.Errorf("leftovers: %v", left)
	}
}

func TestSanitizeFilename(t *testing.T) {
	cases := map[string]string{
		"respiro.mp4":         "respiro.mp4",
		"../../etc/passwd":    "passwd",
		`C:\Users\x\a.png`:    "a.png",
		"":                    "file",
		"..":                  "file",
		"meta.json":           "_meta.json",
		"a\nb.txt":            "ab.txt",
		"  spazi intorno.md ": "spazi intorno.md",
	}
	for in, want := range cases {
		if got := SanitizeFilename(in); got != want {
			t.Errorf("SanitizeFilename(%q) = %q, want %q", in, got, want)
		}
	}
}
