package server

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/mattparadis/viewfinder/internal/api"
	"github.com/mattparadis/viewfinder/internal/store"
)

// Notes are written only from the page: the CLI reads, resolves and reopens them.
// The routes that change them are behind CrossOriginProtection like every other one.

const maxNoteBody = 256 << 10

func (s *Server) handleNotes(w http.ResponseWriter, r *http.Request) {
	m, notes, err := s.store.Notes(r.PathValue("id"))
	if err != nil {
		s.noteError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, api.NewNotes(m, notes))
}

func (s *Server) handleAddNote(w http.ResponseWriter, r *http.Request) {
	var n store.Note
	if !s.readNoteBody(w, r, &n) {
		return
	}
	s.changeNote(w, http.StatusCreated, func() (store.Meta, store.Note, error) {
		return s.store.AddNote(r.PathValue("id"), n)
	})
}

func (s *Server) handleUpdateNote(w http.ResponseWriter, r *http.Request) {
	var c store.NoteChange
	if !s.readNoteBody(w, r, &c) {
		return
	}
	if c.Text == nil && c.Resolved == nil {
		s.jsonError(w, http.StatusBadRequest, "niente da cambiare: serve text o resolved")
		return
	}
	s.changeNote(w, http.StatusOK, func() (store.Meta, store.Note, error) {
		return s.store.UpdateNote(r.PathValue("id"), r.PathValue("note"), c)
	})
}

func (s *Server) handleDeleteNote(w http.ResponseWriter, r *http.Request) {
	s.changeNote(w, http.StatusOK, func() (store.Meta, store.Note, error) {
		return s.store.DeleteNote(r.PathValue("id"), r.PathValue("note"))
	})
}

// changeNote applies a change, tells the open pages, and answers with the note.
func (s *Server) changeNote(w http.ResponseWriter, status int, change func() (store.Meta, store.Note, error)) {
	s.notesMu.Lock()
	m, n, err := change()
	if err == nil {
		data, _ := json.Marshal(api.NotesEvent{ID: m.ID, Open: m.OpenNotes})
		s.hub.publish(event{name: "notes", data: data})
	}
	s.notesMu.Unlock()
	if err != nil {
		s.noteError(w, err)
		return
	}
	writeJSON(w, status, n)
}

func (s *Server) readNoteBody(w http.ResponseWriter, r *http.Request, v any) bool {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxNoteBody))
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		s.jsonError(w, http.StatusRequestEntityTooLarge, "commento troppo grande")
		return false
	}
	if err == nil {
		err = json.Unmarshal(body, v)
	}
	if err != nil {
		s.jsonError(w, http.StatusBadRequest, "JSON non valido: "+err.Error())
		return false
	}
	return true
}

func (s *Server) noteError(w http.ResponseWriter, err error) {
	var invalid store.InvalidNoteError
	switch {
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrNoteNotFound):
		s.jsonError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrNotAnnotatable):
		s.jsonError(w, http.StatusUnprocessableEntity, err.Error())
	case errors.As(err, &invalid):
		s.jsonError(w, http.StatusBadRequest, err.Error())
	default:
		s.serverError(w, err)
	}
}
