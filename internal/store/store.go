// Package store keeps pushed items on disk: one directory per item, holding the file, meta.json
// and, when the human commented on it, the notes.
// The filesystem is the only source of truth; nothing is cached in memory.
package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"

	"github.com/mattparadis/viewfinder/internal/media"
)

const (
	metaName = "meta.json"
	tmpDir   = ".tmp"
	idLayout = "20060102-150405"
)

var (
	ErrNotFound = errors.New("elemento non trovato")
	ErrTooLarge = errors.New("file troppo grande")

	idRE = regexp.MustCompile(`^\d{8}-\d{6}-[0-9a-f]{4}$`)
)

// Meta is what meta.json holds.
type Meta struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Note      string     `json:"note,omitempty"`
	Filename  string     `json:"filename"`
	Mime      string     `json:"mime"`
	Size      int64      `json:"size"`
	Project   string     `json:"project,omitempty"`
	Host      string     `json:"host,omitempty"`
	CreatedAt time.Time  `json:"created_at"`
	Version   int        `json:"version,omitempty"`    // 1 for a new item, +1 at every update
	UpdatedAt *time.Time `json:"updated_at,omitempty"` // last time the file was replaced
	ViewedAt  *time.Time `json:"viewed_at,omitempty"`
	OpenNotes int        `json:"open_notes,omitempty"` // copy of the count in the notes file, for the list
}

// Updated reports whether the file was replaced at least once.
func (m Meta) Updated() bool { return m.UpdatedAt != nil }

// Rev is the version number, at least 1 (items stored before updates existed have none).
func (m Meta) Rev() int { return max(m.Version, 1) }

// Active is when the item last changed: the last update, or its creation.
// It orders the list and decides retention.
func (m Meta) Active() time.Time {
	if m.UpdatedAt != nil {
		return *m.UpdatedAt
	}
	return m.CreatedAt
}

// Kind is how the item is rendered.
func (m Meta) Kind() media.Kind { return media.KindOf(m.Filename, m.Mime) }

// Store is a data directory.
type Store struct {
	dir string
	now func() time.Time
	mu  sync.Mutex // serializes writes to meta.json and the notes, and directory moves
}

// Open creates the data directory if needed and removes leftovers of interrupted uploads.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dir, tmpDir), 0o755); err != nil {
		return nil, err
	}
	entries, _ := os.ReadDir(filepath.Join(dir, tmpDir))
	for _, e := range entries {
		os.RemoveAll(filepath.Join(dir, tmpDir, e.Name()))
	}
	return &Store{dir: dir, now: time.Now}, nil
}

// SetClock replaces the clock; for tests.
func (s *Store) SetClock(now func() time.Time) { s.now = now }

// Dir is the data directory.
func (s *Store) Dir() string { return s.dir }

// ValidID reports whether id has the shape of an item id (and so is safe as a path element).
func ValidID(id string) bool { return idRE.MatchString(id) }

// Staged is an uploaded file written to a temporary directory, not yet visible.
type Staged struct {
	s        *Store
	dir      string
	filename string
	size     int64
	head     []byte
}

// Stage copies r to a temporary directory, failing with ErrTooLarge past max bytes (0 = no limit).
func (s *Store) Stage(filename string, r io.Reader, max int64) (*Staged, error) {
	filename = SanitizeFilename(filename)
	dir, err := os.MkdirTemp(filepath.Join(s.dir, tmpDir), "up-")
	if err != nil {
		return nil, err
	}
	st := &Staged{s: s, dir: dir, filename: filename}
	f, err := os.OpenFile(filepath.Join(dir, filename), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		st.Abort()
		return nil, err
	}
	src := r
	if max > 0 {
		src = io.LimitReader(r, max+1)
	}
	hw := &headWriter{}
	n, err := io.Copy(io.MultiWriter(f, hw), src)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && max > 0 && n > max {
		err = ErrTooLarge
	}
	if err != nil {
		st.Abort()
		return nil, err
	}
	st.size, st.head = n, hw.buf
	return st, nil
}

// Filename is the sanitized name the file will have.
func (st *Staged) Filename() string { return st.filename }

// Abort discards the staged file.
func (st *Staged) Abort() { os.RemoveAll(st.dir) }

// Commit writes meta.json and makes the item visible. Title defaults to the file name.
func (st *Staged) Commit(m Meta) (Meta, error) {
	s := st.s
	m.Filename = st.filename
	m.Size = st.size
	m.Mime = media.DetectMime(st.filename, st.head)
	m.CreatedAt = s.now()
	m.Version = 1
	m.UpdatedAt = nil
	m.ViewedAt = nil
	m.OpenNotes = 0
	if strings.TrimSpace(m.Title) == "" {
		m.Title = st.filename
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for range 100 {
		m.ID = newID(m.CreatedAt)
		if err := writeMeta(st.dir, m); err != nil {
			st.Abort()
			return Meta{}, err
		}
		err := os.Rename(st.dir, filepath.Join(s.dir, m.ID))
		if err == nil {
			return m, nil
		}
		if !errors.Is(err, os.ErrExist) && !isNotEmpty(err) {
			st.Abort()
			return Meta{}, err
		}
	}
	st.Abort()
	return Meta{}, errors.New("impossibile generare un id univoco")
}

// Replace puts the staged file in place of an existing item's file: same id, version + 1,
// marked as not viewed. Title and note change only when given.
func (st *Staged) Replace(id string, m Meta) (Meta, error) {
	s := st.s
	defer st.Abort()
	s.mu.Lock()
	defer s.mu.Unlock()
	old, err := s.Get(id)
	if err != nil {
		return Meta{}, err
	}
	dir := filepath.Join(s.dir, id)
	// Move the new file next to the old one first (same filesystem), then into its name:
	// the rename replaces an old file with the same name atomically.
	incoming := filepath.Join(dir, ".incoming-"+randHex(4))
	if err := os.Rename(filepath.Join(st.dir, st.filename), incoming); err != nil {
		return Meta{}, err
	}
	if err := os.Rename(incoming, filepath.Join(dir, st.filename)); err != nil {
		os.Remove(incoming)
		return Meta{}, err
	}
	now := s.now()
	updated := old
	updated.Filename = st.filename
	updated.Size = st.size
	updated.Mime = media.DetectMime(st.filename, st.head)
	updated.Version = old.Rev() + 1
	updated.UpdatedAt = &now
	updated.ViewedAt = nil
	if strings.TrimSpace(m.Title) != "" {
		updated.Title = m.Title
	} else if old.Title == old.Filename {
		updated.Title = st.filename // the title was the default: follow the new name
	}
	if m.Note != "" {
		updated.Note = m.Note
	}
	if err := writeMeta(dir, updated); err != nil {
		return Meta{}, err
	}
	if old.Filename != st.filename {
		os.Remove(filepath.Join(dir, old.Filename))
	}
	return updated, nil
}

// FindByName returns the most recently active item with this file name, project and host:
// the one a push of the same file updates.
func (s *Store) FindByName(filename, project, host string) (Meta, bool, error) {
	filename = SanitizeFilename(filename)
	items, err := s.List()
	if err != nil {
		return Meta{}, false, err
	}
	for _, m := range items {
		if m.Filename == filename && m.Project == project && m.Host == host {
			return m, true, nil
		}
	}
	return Meta{}, false, nil
}

// Add stages and commits in one step.
func (s *Store) Add(m Meta, r io.Reader, max int64) (Meta, error) {
	st, err := s.Stage(m.Filename, r, max)
	if err != nil {
		return Meta{}, err
	}
	return st.Commit(m)
}

// List returns all items, most recently active first. Directories with an unreadable meta.json are skipped.
func (s *Store) List() ([]Meta, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}
	items := make([]Meta, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() || !ValidID(e.Name()) {
			continue
		}
		m, err := readMeta(filepath.Join(s.dir, e.Name()))
		if err != nil || m.ID != e.Name() {
			continue
		}
		items = append(items, m)
	}
	sort.Slice(items, func(i, j int) bool {
		ai, aj := items[i].Active(), items[j].Active()
		if !ai.Equal(aj) {
			return ai.After(aj)
		}
		return items[i].ID > items[j].ID
	})
	return items, nil
}

// Latest returns the newest item, or ErrNotFound when the store is empty.
func (s *Store) Latest() (Meta, error) {
	items, err := s.List()
	if err != nil {
		return Meta{}, err
	}
	if len(items) == 0 {
		return Meta{}, ErrNotFound
	}
	return items[0], nil
}

// Get returns one item.
func (s *Store) Get(id string) (Meta, error) {
	if !ValidID(id) {
		return Meta{}, ErrNotFound
	}
	m, err := readMeta(filepath.Join(s.dir, id))
	if errors.Is(err, os.ErrNotExist) {
		return Meta{}, ErrNotFound
	}
	return m, err
}

// Path is where the item's file lives.
func (s *Store) Path(m Meta) string { return filepath.Join(s.dir, m.ID, m.Filename) }

// MarkViewed sets viewed_at the first time an item is shown.
func (s *Store) MarkViewed(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	m, err := s.Get(id)
	if err != nil || m.ViewedAt != nil {
		return err
	}
	now := s.now()
	m.ViewedAt = &now
	return writeMeta(filepath.Join(s.dir, id), m)
}

// Delete removes items by id and returns those actually removed.
func (s *Store) Delete(ids ...string) ([]Meta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var removed []Meta
	for _, id := range ids {
		m, err := s.Get(id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return removed, err
		}
		if err := s.remove(id); err != nil {
			return removed, err
		}
		removed = append(removed, m)
	}
	return removed, nil
}

// remove moves the directory out of sight first, so a half-deleted item never shows up in List.
func (s *Store) remove(id string) error {
	trash := filepath.Join(s.dir, tmpDir, "rm-"+id)
	if err := os.Rename(filepath.Join(s.dir, id), trash); err != nil {
		return err
	}
	return os.RemoveAll(trash)
}

// Older returns the items last active at or before cutoff.
func (s *Store) Older(cutoff time.Time) ([]Meta, error) {
	items, err := s.List()
	if err != nil {
		return nil, err
	}
	var old []Meta
	for _, m := range items {
		if !m.Active().After(cutoff) {
			old = append(old, m)
		}
	}
	return old, nil
}

// Prune deletes the items last active at or before cutoff. With dryRun it only reports them.
func (s *Store) Prune(cutoff time.Time, dryRun bool) ([]Meta, error) {
	old, err := s.Older(cutoff)
	if err != nil || dryRun {
		return old, err
	}
	ids := make([]string, len(old))
	for i, m := range old {
		ids[i] = m.ID
	}
	return s.Delete(ids...)
}

// Expire deletes the items not active for longer than keep; keep <= 0 disables it.
func (s *Store) Expire(keep time.Duration) ([]Meta, error) {
	if keep <= 0 {
		return nil, nil
	}
	return s.Prune(s.now().Add(-keep), false)
}

// KindStats is the count and size of items of one kind.
type KindStats struct {
	Kind  media.Kind `json:"kind"`
	Count int        `json:"count"`
	Bytes int64      `json:"bytes"`
}

// Stats summarizes the store.
type Stats struct {
	Count  int         `json:"count"`
	Bytes  int64       `json:"bytes"`
	Oldest *Meta       `json:"oldest,omitempty"`
	Newest *Meta       `json:"newest,omitempty"`
	Kinds  []KindStats `json:"kinds"`
}

// Summarize computes Stats for a list of items (newest first, as List returns them).
func Summarize(items []Meta) Stats {
	st := Stats{Count: len(items), Kinds: []KindStats{}}
	if len(items) > 0 {
		newest, oldest := items[0], items[len(items)-1]
		st.Newest, st.Oldest = &newest, &oldest
	}
	byKind := map[media.Kind]*KindStats{}
	for _, m := range items {
		st.Bytes += m.Size
		k := m.Kind()
		if byKind[k] == nil {
			byKind[k] = &KindStats{Kind: k}
		}
		byKind[k].Count++
		byKind[k].Bytes += m.Size
	}
	for _, k := range media.Kinds {
		if ks := byKind[k]; ks != nil {
			st.Kinds = append(st.Kinds, *ks)
		}
	}
	return st
}

// Stats summarizes the whole store.
func (s *Store) Stats() (Stats, error) {
	items, err := s.List()
	if err != nil {
		return Stats{}, err
	}
	return Summarize(items), nil
}

// SanitizeFilename keeps only the base name, without control characters, and never one of the
// store's own files.
func SanitizeFilename(name string) string {
	name = filepath.Base(strings.ReplaceAll(name, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '/' {
			return -1
		}
		return r
	}, name)
	name = strings.TrimSpace(name)
	switch name {
	case "", ".", "..":
		return "file"
	case metaName, metaName + ".tmp", notesName, notesName + ".tmp":
		return "_" + name
	}
	if len(name) > 200 {
		ext := filepath.Ext(name)
		if len(ext) > 20 {
			ext = ""
		}
		name = name[:200-len(ext)] + ext
	}
	return name
}

func newID(t time.Time) string { return t.UTC().Format(idLayout) + "-" + randHex(2) }

func randHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func readMeta(dir string) (Meta, error) {
	data, err := os.ReadFile(filepath.Join(dir, metaName))
	if err != nil {
		return Meta{}, err
	}
	var m Meta
	if err := json.Unmarshal(data, &m); err != nil {
		return Meta{}, fmt.Errorf("%s: %w", dir, err)
	}
	return m, nil
}

// writeMeta replaces meta.json atomically.
func writeMeta(dir string, m Meta) error { return writeJSON(dir, metaName, m) }

// writeJSON replaces a file atomically.
func writeJSON(dir, name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, name+".tmp")
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, name))
}

func isNotEmpty(err error) bool { return errors.Is(err, syscall.ENOTEMPTY) }

// headWriter keeps the first 512 bytes written, for content sniffing.
type headWriter struct{ buf []byte }

func (h *headWriter) Write(p []byte) (int, error) {
	if room := 512 - len(h.buf); room > 0 {
		h.buf = append(h.buf, p[:min(room, len(p))]...)
	}
	return len(p), nil
}
