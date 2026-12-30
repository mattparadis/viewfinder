package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func addNote(t *testing.T, s *Store, id, text string) Note {
	t.Helper()
	_, n, err := s.AddNote(id, Note{Text: text, Quote: "ciao", Prefix: "a ", Suffix: " b", Section: "Titolo"})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func replaceFile(t *testing.T, s *Store, id, name, content string) Meta {
	t.Helper()
	st, err := s.Stage(name, strings.NewReader(content), 0)
	if err != nil {
		t.Fatal(err)
	}
	m, err := st.Replace(id, Meta{})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestNoteLifecycle(t *testing.T) {
	s, c := newStore(t)
	m := add(t, s, "a.md", "ciao")
	c.t = c.t.Add(time.Minute)
	add(t, s, "b.md", "altro")

	n := addNote(t, s, m.ID, "  da rivedere \n")
	if n.ID == "" || n.Text != "da rivedere" || n.Rev != 1 || !n.CreatedAt.Equal(c.t) || !n.Open() {
		t.Errorf("note = %+v", n)
	}
	second := addNote(t, s, m.ID, "anche questo")

	yes, no, text := true, false, "nuovo testo"
	if _, got, err := s.UpdateNote(m.ID, n.ID, NoteChange{Resolved: &yes, Text: &text}); err != nil || got.Open() || got.Text != text {
		t.Errorf("resolve: %+v, %v", got, err)
	}
	resolvedAt := c.t
	c.t = c.t.Add(time.Minute)
	if _, got, _ := s.UpdateNote(m.ID, n.ID, NoteChange{Resolved: &yes}); !got.ResolvedAt.Equal(resolvedAt) {
		t.Errorf("resolving twice moved the date: %v", got.ResolvedAt)
	}
	got, _ := s.Get(m.ID)
	if got.OpenNotes != 1 {
		t.Errorf("open = %d, want 1", got.OpenNotes)
	}
	if !got.Active().Equal(m.Active()) {
		t.Error("notes changed Active")
	}
	if items, _ := s.List(); items[1].ID != m.ID || items[1].OpenNotes != 1 {
		t.Errorf("notes changed the order of the list: %+v", items)
	}
	if meta, _, _ := s.UpdateNote(m.ID, n.ID, NoteChange{Resolved: &no}); meta.OpenNotes != 2 {
		t.Errorf("open after reopen = %d", meta.OpenNotes)
	}
	if meta, _, err := s.DeleteNote(m.ID, second.ID); err != nil || meta.OpenNotes != 1 {
		t.Errorf("delete: %+v, %v", meta, err)
	}
	if _, _, err := s.DeleteNote(m.ID, second.ID); !errors.Is(err, ErrNoteNotFound) {
		t.Errorf("second delete: %v", err)
	}
	if _, notes, err := s.Notes(m.ID); err != nil || len(notes) != 1 || notes[0].ID != n.ID {
		t.Errorf("notes = %+v, %v", notes, err)
	}
}

func TestNotesSurviveUpdatesAndGoWithTheItem(t *testing.T) {
	s, _ := newStore(t)
	m := add(t, s, "a.md", "ciao")
	n := addNote(t, s, m.ID, "x")
	for _, name := range []string{"a.md", "b.html", "c.png"} {
		if got := replaceFile(t, s, m.ID, name, "ciao v2"); got.OpenNotes != 1 {
			t.Errorf("%s: open = %d after update", name, got.OpenNotes)
		}
	}
	if err := s.MarkViewed(m.ID); err != nil {
		t.Fatal(err)
	}
	meta, notes, err := s.Notes(m.ID)
	if err != nil || len(notes) != 1 || notes[0] != n || meta.Rev() != 4 || meta.OpenNotes != 1 {
		t.Errorf("after updates: %+v %+v %v", meta, notes, err)
	}
	// The item is an image now: no new notes, but the old ones can still be resolved.
	if _, _, err := s.AddNote(m.ID, Note{Text: "x", Quote: "y"}); !errors.Is(err, ErrNotAnnotatable) {
		t.Errorf("note on an image: %v", err)
	}
	yes := true
	if _, _, err := s.UpdateNote(m.ID, n.ID, NoteChange{Resolved: &yes}); err != nil {
		t.Error(err)
	}
	if _, err := s.Delete(m.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Notes(m.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("notes after delete: %v", err)
	}
	if _, _, err := s.AddNote(m.ID, Note{Text: "x", Quote: "y"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("add after delete: %v", err)
	}
	if _, err := os.Stat(filepath.Join(s.Dir(), m.ID)); !os.IsNotExist(err) {
		t.Errorf("directory left behind: %v", err)
	}
}

func TestNoteLimits(t *testing.T) {
	s, _ := newStore(t)
	m := add(t, s, "a.txt", "ciao")
	long := func(n int) string { return strings.Repeat("è", n) }
	for name, n := range map[string]Note{
		"empty text":     {Text: " \n", Quote: "q"},
		"empty quote":    {Text: "t", Quote: " \t"},
		"long text":      {Text: long(MaxNoteText + 1), Quote: "q"},
		"long quote":     {Text: "t", Quote: long(MaxNoteQuote + 1)},
		"future version": {Text: "t", Quote: "q", Rev: 2},
		"bad version":    {Text: "t", Quote: "q", Rev: -1},
	} {
		var invalid InvalidNoteError
		if _, _, err := s.AddNote(m.ID, n); !errors.As(err, &invalid) {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	_, n, err := s.AddNote(m.ID, Note{Text: long(MaxNoteText), Quote: long(MaxNoteQuote),
		Prefix: long(300) + "p", Suffix: "s" + long(300), Section: long(300)})
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(n.Prefix)) != MaxNoteContext || !strings.HasSuffix(n.Prefix, "p") ||
		len([]rune(n.Suffix)) != MaxNoteContext || !strings.HasPrefix(n.Suffix, "s") || len([]rune(n.Section)) != MaxNoteSection {
		t.Errorf("context not cut on the far side: %+v", n)
	}
	empty := ""
	if _, _, err := s.UpdateNote(m.ID, n.ID, NoteChange{Text: &empty}); err == nil {
		t.Error("a note was emptied")
	}
}

func TestConcurrentNotesAndUpdates(t *testing.T) {
	s, _ := newStore(t)
	m := add(t, s, "a.md", "ciao")
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(3)
		go func() {
			defer wg.Done()
			if _, _, err := s.AddNote(m.ID, Note{Text: fmt.Sprint(i), Quote: "q"}); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			st, err := s.Stage("a.md", strings.NewReader("v"), 0)
			if err == nil {
				_, err = st.Replace(m.ID, Meta{})
			}
			if err != nil {
				t.Error(err)
			}
		}()
		go func() { defer wg.Done(); s.MarkViewed(m.ID) }()
	}
	wg.Wait()
	meta, notes, err := s.Notes(m.ID)
	if err != nil || len(notes) != 20 || meta.OpenNotes != 20 || meta.Rev() != 21 {
		t.Errorf("notes %d, open %d, rev %d, %v", len(notes), meta.OpenNotes, meta.Rev(), err)
	}
}

func TestCorruptNotesAreNotOverwritten(t *testing.T) {
	s, _ := newStore(t)
	m := add(t, s, "a.md", "ciao")
	path := filepath.Join(s.Dir(), m.ID, notesName)
	os.WriteFile(path, []byte("{"), 0o644)
	if _, _, err := s.AddNote(m.ID, Note{Text: "t", Quote: "q"}); err == nil {
		t.Error("added a note over an unreadable file")
	}
	if data, _ := os.ReadFile(path); string(data) != "{" {
		t.Errorf("file overwritten: %q", data)
	}
}

func TestNotesFileNameIsReserved(t *testing.T) {
	if got := SanitizeFilename(notesName); got == notesName {
		t.Errorf("a pushed file can take the name %q", got)
	}
}
