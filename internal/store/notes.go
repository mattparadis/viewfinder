package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/mattparadis/viewfinder/internal/media"
)

// notesName sits next to meta.json. A pushed file can legitimately be called notes.json,
// hence the longer name, which SanitizeFilename reserves.
const notesName = ".viewfinder-notes.json"

// Limits of a note, in characters. The context (prefix, suffix, section) is cut to fit;
// a text or quote that is too long is refused.
const (
	MaxNoteText    = 4000
	MaxNoteQuote   = 4000
	MaxNoteContext = 200
	MaxNoteSection = 200
	MaxNotes       = 500 // per item
)

var (
	ErrNoteNotFound   = errors.New("commento non trovato")
	ErrNotAnnotatable = errors.New("i commenti si possono scrivere solo su markdown, HTML, codice e testo")
)

// InvalidNoteError says why a note was refused.
type InvalidNoteError string

func (e InvalidNoteError) Error() string { return string(e) }

// Note is a comment written by the human on a passage of an item. The passage is identified by
// its text and what surrounds it, not by a position, so the note can be found again after an update.
type Note struct {
	ID         string     `json:"id"` // unique within the item
	Text       string     `json:"text"`
	Quote      string     `json:"quote"`
	Prefix     string     `json:"prefix"`
	Suffix     string     `json:"suffix"`
	Section    string     `json:"section"` // nearest heading before the quote
	Rev        int        `json:"rev"`     // version of the item it was written on
	CreatedAt  time.Time  `json:"created_at"`
	ResolvedAt *time.Time `json:"resolved_at,omitempty"`
}

// Open reports whether the note is still to be dealt with.
func (n Note) Open() bool { return n.ResolvedAt == nil }

// NoteChange is a partial update of a note: nil fields stay as they are.
type NoteChange struct {
	Text     *string `json:"text,omitempty"`
	Resolved *bool   `json:"resolved,omitempty"`
}

// Annotatable reports whether notes can be written on the item.
func (m Meta) Annotatable() bool {
	switch m.Kind() {
	case media.Markdown, media.HTML, media.Code, media.Text:
		return true
	}
	return false
}

// CountOpen is the number of open notes.
func CountOpen(notes []Note) int {
	n := 0
	for _, note := range notes {
		if note.Open() {
			n++
		}
	}
	return n
}

// Notes returns an item and its notes, oldest first.
func (s *Store) Notes(id string) (Meta, []Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.notes(id)
}

// notes reads an item and its notes; the caller holds the lock.
func (s *Store) notes(id string) (Meta, []Note, error) {
	m, err := s.Get(id)
	if err != nil {
		return Meta{}, nil, err
	}
	path := filepath.Join(s.dir, id, notesName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return m, []Note{}, nil
	}
	if err != nil {
		return Meta{}, nil, err
	}
	notes := []Note{}
	if err := json.Unmarshal(data, &notes); err != nil {
		return Meta{}, nil, fmt.Errorf("%s: %w", path, err)
	}
	return m, notes, nil
}

// saveNotes writes the notes, then the open count in meta.json, which spares List from opening
// one more file per item. The caller holds the lock.
func (s *Store) saveNotes(m Meta, notes []Note) (Meta, error) {
	dir := filepath.Join(s.dir, m.ID)
	if err := writeJSON(dir, notesName, notes); err != nil {
		return m, err
	}
	if open := CountOpen(notes); open != m.OpenNotes {
		m.OpenNotes = open
		return m, writeMeta(dir, m)
	}
	return m, nil
}

// AddNote stores a note. Only Text, Quote, Prefix, Suffix, Section and Rev are taken from n;
// Rev is the version the human was looking at, 0 meaning the current one.
func (s *Store) AddNote(id string, n Note) (Meta, Note, error) {
	text, err := noteText(n.Text)
	if err != nil {
		return Meta{}, Note{}, err
	}
	if strings.TrimSpace(n.Quote) == "" {
		return Meta{}, Note{}, InvalidNoteError("manca il testo selezionato")
	}
	if utf8.RuneCountInString(n.Quote) > MaxNoteQuote {
		return Meta{}, Note{}, InvalidNoteError(fmt.Sprintf("selezione troppo lunga: il limite è %d caratteri", MaxNoteQuote))
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	m, notes, err := s.notes(id)
	if err != nil {
		return Meta{}, Note{}, err
	}
	if !m.Annotatable() {
		return Meta{}, Note{}, ErrNotAnnotatable
	}
	if n.Rev == 0 {
		n.Rev = m.Rev()
	}
	if n.Rev < 1 || n.Rev > m.Rev() {
		return Meta{}, Note{}, InvalidNoteError(fmt.Sprintf("versione %d inesistente", n.Rev))
	}
	if len(notes) >= MaxNotes {
		return Meta{}, Note{}, InvalidNoteError(fmt.Sprintf("troppi commenti su questo elemento: il limite è %d", MaxNotes))
	}
	note := Note{
		ID:        newNoteID(notes),
		Text:      text,
		Quote:     n.Quote,
		Prefix:    lastRunes(n.Prefix, MaxNoteContext), // the part next to the quote matters
		Suffix:    firstRunes(n.Suffix, MaxNoteContext),
		Section:   firstRunes(strings.TrimSpace(n.Section), MaxNoteSection),
		Rev:       n.Rev,
		CreatedAt: s.now(),
	}
	m, err = s.saveNotes(m, append(notes, note))
	return m, note, err
}

// UpdateNote changes the text of a note, or resolves or reopens it.
// Resolving a resolved note keeps its original date.
func (s *Store) UpdateNote(id, noteID string, c NoteChange) (Meta, Note, error) {
	var text string
	if c.Text != nil {
		var err error
		if text, err = noteText(*c.Text); err != nil {
			return Meta{}, Note{}, err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	m, notes, i, err := s.findNote(id, noteID)
	if err != nil {
		return Meta{}, Note{}, err
	}
	n := &notes[i]
	if c.Text != nil {
		n.Text = text
	}
	if c.Resolved != nil && *c.Resolved == n.Open() {
		n.ResolvedAt = nil
		if *c.Resolved {
			now := s.now()
			n.ResolvedAt = &now
		}
	}
	m, err = s.saveNotes(m, notes)
	return m, *n, err
}

// DeleteNote removes a note and returns it.
func (s *Store) DeleteNote(id, noteID string) (Meta, Note, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, notes, i, err := s.findNote(id, noteID)
	if err != nil {
		return Meta{}, Note{}, err
	}
	n := notes[i]
	m, err = s.saveNotes(m, append(notes[:i], notes[i+1:]...))
	return m, n, err
}

func (s *Store) findNote(id, noteID string) (Meta, []Note, int, error) {
	m, notes, err := s.notes(id)
	if err != nil {
		return Meta{}, nil, 0, err
	}
	for i, n := range notes {
		if n.ID == noteID {
			return m, notes, i, nil
		}
	}
	return Meta{}, nil, 0, ErrNoteNotFound
}

func noteText(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", InvalidNoteError("il commento è vuoto")
	}
	if utf8.RuneCountInString(s) > MaxNoteText {
		return "", InvalidNoteError(fmt.Sprintf("commento troppo lungo: il limite è %d caratteri", MaxNoteText))
	}
	return s, nil
}

func newNoteID(notes []Note) string {
	for {
		id := randHex(2)
		taken := false
		for _, n := range notes {
			taken = taken || n.ID == id
		}
		if !taken {
			return id
		}
	}
}

func firstRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func lastRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[len(r)-n:])
	}
	return s
}
