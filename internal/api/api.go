// Package api holds the JSON types exchanged between the server and the CLI.
package api

import (
	"time"

	"github.com/mattparadis/viewfinder/internal/store"
)

// ServerInfo describes a running server. It is also written to DATA/server.json at startup,
// so that `status` can report the last known configuration when the server is down.
type ServerInfo struct {
	Version   string        `json:"version"`
	Addr      string        `json:"addr"`
	PublicURL string        `json:"public_url,omitempty"`
	DataDir   string        `json:"data_dir"`
	Keep      time.Duration `json:"keep"`
	MaxUpload int64         `json:"max_upload"`
	PID       int           `json:"pid"`
	StartedAt time.Time     `json:"started_at"`
}

// Status is the answer of GET /api/status.
type Status struct {
	ServerInfo
	Stats store.Stats `json:"stats"`
}

// Item is an item with the URL of its page.
type Item struct {
	store.Meta
	URL      string `json:"url"`
	Replaced bool   `json:"replaced,omitempty"` // in a push response: an existing item was updated
}

// PruneRequest is the body of POST /api/prune: delete items created at or before Before.
type PruneRequest struct {
	Before time.Time `json:"before"`
	DryRun bool      `json:"dry_run"`
}

// PruneResult lists the items deleted (or that would be, with DryRun).
type PruneResult struct {
	Count int          `json:"count"`
	Bytes int64        `json:"bytes"`
	Items []store.Meta `json:"items"`
}

// NewPruneResult summarizes a list of items.
func NewPruneResult(items []store.Meta) PruneResult {
	if items == nil {
		items = []store.Meta{}
	}
	return PruneResult{Count: len(items), Bytes: store.Summarize(items).Bytes, Items: items}
}

// Notes is the answer of GET /api/items/{id}/notes.
type Notes struct {
	Item     string       `json:"item"`
	Title    string       `json:"title"`
	Filename string       `json:"filename"`
	Rev      int          `json:"rev"`  // current version of the item
	Open     int          `json:"open"` // open notes, whatever Notes is filtered to
	Notes    []store.Note `json:"notes"`
}

// NewNotes puts together an item and its notes.
func NewNotes(m store.Meta, notes []store.Note) Notes {
	return Notes{Item: m.ID, Title: m.Title, Filename: m.Filename, Rev: m.Rev(), Open: store.CountOpen(notes), Notes: notes}
}

// NotesEvent is the data of the "notes" Server-Sent Event.
type NotesEvent struct {
	ID   string `json:"id"` // item
	Open int    `json:"open"`
}

// Error is the body of every non-2xx JSON response.
type Error struct {
	Error string `json:"error"`
}
