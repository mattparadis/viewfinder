// Package server is the HTTP side of viewfinder: the page, the raw files, SSE and the JSON API.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/mattparadis/viewfinder/internal/api"
	"github.com/mattparadis/viewfinder/internal/format"
	"github.com/mattparadis/viewfinder/internal/media"
	"github.com/mattparadis/viewfinder/internal/render"
	"github.com/mattparadis/viewfinder/internal/store"
	"github.com/mattparadis/viewfinder/web"
)

// Config is what `viewfinder serve` is started with.
type Config struct {
	Addr      string
	DataDir   string
	PublicURL string
	Keep      time.Duration
	MaxUpload int64
	Version   string
}

// ServerInfoFile is the name of the file, in the data directory, describing the last started server.
const ServerInfoFile = "server.json"

// Server serves one store.
type Server struct {
	info   api.ServerInfo
	store  *store.Store
	hub    *hub
	render *render.Renderer
	tmpl   *template.Template
	log    *slog.Logger
	mux    *http.ServeMux

	annotator *annotator
	notesMu   sync.Mutex // keeps "notes" events in the order of the changes they report
}

// New builds the server and its routes.
func New(info api.ServerInfo, st *store.Store, log *slog.Logger) (*Server, error) {
	s := &Server{info: info, store: st, hub: newHub(), render: render.New(), log: log, mux: http.NewServeMux()}
	tmpl, err := template.New("").Funcs(template.FuncMap{
		"size":      format.Size,
		"clock":     format.Clock,
		"ago":       func(t time.Time) string { return format.Ago(t, time.Now()) },
		"day":       func(t time.Time) string { return format.Day(t, time.Now()) },
		"iso":       func(t time.Time) string { return t.Format(time.RFC3339) },
		"kindLabel": kindLabel,
		"raw":       func(m store.Meta) string { return fmt.Sprintf("/raw/%s?v=%d", m.ID, m.Rev()) },
		"annotated": func(m store.Meta) string { return fmt.Sprintf("/raw/%s?annotate=1&v=%d", m.ID, m.Rev()) },
		"fresh":     func(m store.Meta) bool { return m.Updated() && time.Since(*m.UpdatedAt) < 10*time.Second },
	}).ParseFS(web.FS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s.tmpl = tmpl
	if s.annotator, err = newAnnotator(web.FS); err != nil {
		return nil, err
	}
	static, err := fs.Sub(web.FS, "static")
	if err != nil {
		return nil, err
	}

	// Page.
	s.mux.HandleFunc("GET /{$}", s.handleIndex)
	s.mux.HandleFunc("GET /i/{id}", s.handleItem)
	s.mux.HandleFunc("GET /i/{id}/check", s.handleCheck)
	s.mux.HandleFunc("GET /latest", s.handleLatest)
	s.mux.HandleFunc("GET /list", s.handleList)
	s.mux.HandleFunc("GET /raw/{id}", s.handleRaw)
	s.mux.HandleFunc("GET /events", s.handleEvents)
	s.mux.Handle("GET /static/", http.StripPrefix("/static/", noCache(http.FileServerFS(static))))
	s.mux.HandleFunc("GET /static/chroma.css", s.handleChromaCSS)

	// JSON API, used by the CLI (and by the delete button).
	s.mux.HandleFunc("POST /api/items", s.handlePush)
	s.mux.HandleFunc("PUT /api/items/{id}", s.handlePush)
	s.mux.HandleFunc("GET /api/items", s.handleAPIList)
	s.mux.HandleFunc("DELETE /api/items/{id}", s.handleDelete)
	s.mux.HandleFunc("GET /api/items/{id}/notes", s.handleNotes)
	s.mux.HandleFunc("POST /api/items/{id}/notes", s.handleAddNote)
	s.mux.HandleFunc("PATCH /api/items/{id}/notes/{note}", s.handleUpdateNote)
	s.mux.HandleFunc("DELETE /api/items/{id}/notes/{note}", s.handleDeleteNote)
	s.mux.HandleFunc("GET /api/status", s.handleStatus)
	s.mux.HandleFunc("POST /api/prune", s.handlePrune)
	return s, nil
}

// Handler is the root handler, with protection against cross-origin state changes
// (e.g. a pushed HTML page posting to the API).
func (s *Server) Handler() http.Handler {
	return http.NewCrossOriginProtection().Handler(s.mux)
}

// Run serves until ctx is cancelled. It refuses to listen on anything but loopback:
// exposure is the job of `tailscale serve`.
func Run(ctx context.Context, cfg Config, log *slog.Logger) error {
	st, err := store.Open(cfg.DataDir)
	if err != nil {
		return fmt.Errorf("cartella dati: %w", err)
	}
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return err
	}
	if tcp, ok := ln.Addr().(*net.TCPAddr); !ok || !tcp.IP.IsLoopback() {
		ln.Close()
		return fmt.Errorf("%s non è un indirizzo di loopback: viewfinder ascolta solo in locale (usa tailscale serve per esporlo)", cfg.Addr)
	}
	abs, _ := filepath.Abs(cfg.DataDir)
	info := api.ServerInfo{
		Version:   cfg.Version,
		Addr:      ln.Addr().String(),
		PublicURL: strings.TrimRight(cfg.PublicURL, "/"),
		DataDir:   abs,
		Keep:      cfg.Keep,
		MaxUpload: cfg.MaxUpload,
		PID:       os.Getpid(),
		StartedAt: time.Now(),
	}
	s, err := New(info, st, log)
	if err != nil {
		ln.Close()
		return err
	}
	if err := writeServerInfo(cfg.DataDir, info); err != nil {
		log.Warn("impossibile scrivere server.json", "err", err)
	}

	go s.expireLoop(ctx)

	srv := &http.Server{
		Handler:           s.Handler(),
		ReadHeaderTimeout: 10 * time.Second, // no read/write timeouts: uploads and SSE are long-lived
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
	srv.RegisterOnShutdown(s.hub.close)
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	log.Info("viewfinder in ascolto", "addr", info.Addr, "data", abs, "keep", cfg.Keep.String(), "public_url", info.PublicURL)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

func writeServerInfo(dir string, info api.ServerInfo) error {
	data, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, ServerInfoFile+".tmp")
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(dir, ServerInfoFile))
}

// expireLoop removes items older than Keep at startup and then every hour.
func (s *Server) expireLoop(ctx context.Context) {
	if s.info.Keep <= 0 {
		return
	}
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		removed, err := s.store.Expire(s.info.Keep)
		if err != nil {
			s.log.Error("pulizia automatica", "err", err)
		}
		if len(removed) > 0 {
			s.log.Info("pulizia automatica", "eliminati", len(removed))
			s.publishDeleted(removed)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) publishDeleted(items []store.Meta) {
	ids := make([]string, len(items))
	for i, m := range items {
		ids[i] = m.ID
	}
	data, _ := json.Marshal(ids)
	s.hub.publish(event{name: "deleted", data: data})
}

func (s *Server) itemURL(id string) string {
	base := s.info.PublicURL
	if base == "" {
		base = "http://" + s.info.Addr
	}
	return base + "/i/" + id
}

// --- page --------------------------------------------------------------------

type itemView struct {
	store.Meta
	Body      render.Body
	RenderErr string
}

type pageData struct {
	Version  string
	Items    []store.Meta
	Selected string
	Item     *itemView
	Gone     bool
	NotFound bool
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	s.show(w, r, "")
}

func (s *Server) handleItem(w http.ResponseWriter, r *http.Request) {
	s.show(w, r, r.PathValue("id"))
}

// handleLatest is used by follow mode: the newest item as a fragment, and its URL pushed.
func (s *Server) handleLatest(w http.ResponseWriter, r *http.Request) {
	s.show(w, r, "")
}

// handleCheck is asked by the item on screen when items are deleted or updated (follow off).
// 204 (no swap) if it is unchanged; the new version if it was updated; if it was deleted,
// the newest item (follow on) or a notice.
func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	m, err := s.store.Get(id)
	if err == nil {
		if strconv.Itoa(m.Rev()) == r.FormValue("v") {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		s.show(w, r, id)
		return
	}
	if r.FormValue("follow") == "1" {
		s.show(w, r, "")
		return
	}
	s.renderHTML(w, http.StatusOK, "viewer", pageData{Gone: true})
}

// show renders an item (the newest when id is empty): the whole page,
// or for htmx requests the viewer fragment plus the list, swapped out of band.
func (s *Server) show(w http.ResponseWriter, r *http.Request, id string) {
	status := http.StatusOK
	data := pageData{Version: s.info.Version}
	var m store.Meta
	var err error
	if id == "" {
		m, err = s.store.Latest()
	} else {
		m, err = s.store.Get(id)
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		if id != "" {
			data.NotFound = true
			status = http.StatusNotFound
		}
	case err != nil:
		s.serverError(w, err)
		return
	default:
		if err := s.store.MarkViewed(m.ID); err != nil {
			s.log.Warn("viewed_at", "id", m.ID, "err", err)
		}
		v := &itemView{Meta: m}
		v.Body, err = s.render.Render(m, s.store.Path(m))
		if err != nil {
			v.RenderErr = err.Error()
		}
		data.Item, data.Selected = v, m.ID
	}
	if data.Items, err = s.store.List(); err != nil {
		s.serverError(w, err)
		return
	}

	if r.Header.Get("HX-Request") != "true" {
		s.renderHTML(w, status, "page", data)
		return
	}
	if id == "" {
		push := "/"
		if data.Item != nil {
			push = "/i/" + data.Item.ID
		}
		w.Header().Set("HX-Push-Url", push)
	}
	s.renderHTML(w, status, "viewer", data, "list-oob")
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.List()
	if err != nil {
		s.serverError(w, err)
		return
	}
	sel := r.FormValue("sel")
	found := false
	for _, m := range items {
		if m.ID == sel {
			found = true
			break
		}
	}
	// The item on screen was just deleted and follow mode is about to show the newest.
	if !found && r.FormValue("follow") == "1" && len(items) > 0 {
		sel = items[0].ID
	}
	s.renderHTML(w, http.StatusOK, "list", pageData{Items: items, Selected: sel})
}

func (s *Server) renderHTML(w http.ResponseWriter, status int, name string, data pageData, more ...string) {
	var buf strings.Builder
	for _, n := range append([]string{name}, more...) {
		if err := s.tmpl.ExecuteTemplate(&buf, n, data); err != nil {
			s.serverError(w, err)
			return
		}
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "no-store")
	h.Set("Vary", "HX-Request")
	w.WriteHeader(status)
	io.WriteString(w, buf.String())
}

func (s *Server) handleChromaCSS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/css; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(s.render.CSS())
}

func noCache(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		h.ServeHTTP(w, r)
	})
}

func kindLabel(m store.Meta) string {
	switch m.Kind() {
	case media.Image:
		return "img"
	case media.Video:
		return "video"
	case media.Audio:
		return "audio"
	case media.PDF:
		return "pdf"
	case media.HTML:
		return "html"
	case media.Markdown:
		return "md"
	case media.Code:
		return "code"
	case media.Text:
		return "txt"
	}
	return "file"
}

// --- raw files -----------------------------------------------------------------

// handleRaw serves only files pushed to the store, looked up by id: never arbitrary paths.
// The file is served as it is, except for HTML with ?annotate=1 (see annotate.go).
func (s *Server) handleRaw(w http.ResponseWriter, r *http.Request) {
	m, err := s.store.Get(r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	f, err := os.Open(s.store.Path(m))
	if err != nil {
		s.serverError(w, err)
		return
	}
	defer f.Close()

	h := w.Header()
	h.Set("Content-Type", m.Mime)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=86400")
	// An HTML or SVG file opened directly in a tab must not run as viewfinder's origin.
	// Chromium refuses to render PDFs in a sandbox, and they cannot reach the API anyway.
	if m.Kind() != media.PDF {
		h.Set("Content-Security-Policy", "sandbox allow-scripts")
	}
	disp := "inline"
	if r.FormValue("dl") != "" {
		disp = "attachment"
	}
	h.Set("Content-Disposition", mime.FormatMediaType(disp, map[string]string{"filename": m.Filename}))
	if m.Kind() == media.HTML && r.FormValue("annotate") != "" && r.FormValue("dl") == "" {
		if err := s.annotator.serve(w, r, m, f); err != nil {
			s.log.Warn("html annotabile", "id", m.ID, "err", err)
		}
		return
	}
	http.ServeContent(w, r, m.Filename, m.Active(), f)
}

// --- SSE -----------------------------------------------------------------------

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	rc := http.NewResponseController(w)
	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Accel-Buffering", "no")
	ch := s.hub.subscribe()
	defer s.hub.unsubscribe(ch)

	if _, err := io.WriteString(w, "retry: 3000\n\n"); err != nil {
		return
	}
	rc.Flush()
	ping := time.NewTicker(30 * time.Second) // keeps proxies (tailscale serve) from closing idle streams
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.name, e.data); err != nil {
				return
			}
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
		}
		rc.Flush()
	}
}

// --- JSON API ------------------------------------------------------------------

// handlePush stores an uploaded file.
//
//	POST /api/items       updates the latest item with the same file name, project and host,
//	                      or creates a new one; with the field new=1 always creates one.
//	PUT  /api/items/{id}  replaces the file of that item.
func (s *Server) handlePush(w http.ResponseWriter, r *http.Request) {
	// The limit applies to the file; leave room for the multipart envelope and fields.
	if s.info.MaxUpload > 0 {
		r.Body = http.MaxBytesReader(w, r.Body, s.info.MaxUpload+1<<20)
	}
	staged, fields, ok := s.readUpload(w, r)
	if !ok {
		return
	}
	defer staged.Abort() // no-op once committed or replaced

	meta := store.Meta{Title: fields["title"], Note: fields["note"], Project: fields["project"], Host: fields["host"]}
	target := r.PathValue("id")
	if target == "" && fields["new"] != "1" {
		existing, found, err := s.store.FindByName(staged.Filename(), meta.Project, meta.Host)
		if err != nil {
			s.serverError(w, err)
			return
		}
		if found {
			target = existing.ID
		}
	}

	var m store.Meta
	var err error
	if target != "" {
		m, err = staged.Replace(target, meta)
	} else {
		m, err = staged.Commit(meta)
	}
	if errors.Is(err, store.ErrNotFound) {
		s.jsonError(w, http.StatusNotFound, store.ErrNotFound.Error()+": "+target)
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	name, status := "added", http.StatusCreated
	if m.Updated() && target != "" {
		name, status = "updated", http.StatusOK
	}
	data, _ := json.Marshal(m)
	s.hub.publish(event{name: name, data: data})
	s.log.Info("push", "event", name, "id", m.ID, "version", m.Rev(), "title", m.Title, "project", m.Project, "size", m.Size)
	writeJSON(w, status, api.Item{Meta: m, URL: s.itemURL(m.ID), Replaced: name == "updated"})
}

// readUpload reads the multipart body: the form fields and the file, staged on disk.
// On failure it has already written the error response.
func (s *Server) readUpload(w http.ResponseWriter, r *http.Request) (*store.Staged, map[string]string, bool) {
	mr, err := r.MultipartReader()
	if err != nil {
		s.jsonError(w, http.StatusBadRequest, "serve un multipart/form-data con il campo file")
		return nil, nil, false
	}
	fields := map[string]string{}
	var staged *store.Staged
	fail := func() (*store.Staged, map[string]string, bool) {
		if staged != nil {
			staged.Abort()
		}
		return nil, nil, false
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			s.uploadError(w, err)
			return fail()
		}
		if part.FormName() == "file" {
			if staged != nil {
				s.jsonError(w, http.StatusBadRequest, "un solo file per push")
				return fail()
			}
			if staged, err = s.store.Stage(part.FileName(), part, s.info.MaxUpload); err != nil {
				s.uploadError(w, err)
				return fail()
			}
			continue
		}
		v, err := io.ReadAll(io.LimitReader(part, 64<<10))
		if err != nil {
			s.uploadError(w, err)
			return fail()
		}
		fields[part.FormName()] = strings.TrimSpace(string(v))
	}
	if staged == nil {
		s.jsonError(w, http.StatusBadRequest, "manca il campo file")
		return fail()
	}
	return staged, fields, true
}

func (s *Server) uploadError(w http.ResponseWriter, err error) {
	var tooBig *http.MaxBytesError
	if errors.Is(err, store.ErrTooLarge) || errors.As(err, &tooBig) {
		s.jsonError(w, http.StatusRequestEntityTooLarge,
			fmt.Sprintf("file troppo grande: il limite è %s", format.SizeIEC(s.info.MaxUpload)))
		return
	}
	s.jsonError(w, http.StatusBadRequest, "upload interrotto: "+err.Error())
}

func (s *Server) handleAPIList(w http.ResponseWriter, r *http.Request) {
	items, err := s.store.List()
	if err != nil {
		s.serverError(w, err)
		return
	}
	out := make([]api.Item, len(items))
	for i, m := range items {
		out[i] = api.Item{Meta: m, URL: s.itemURL(m.ID)}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	removed, err := s.store.Delete(r.PathValue("id"))
	if err != nil {
		s.serverError(w, err)
		return
	}
	if len(removed) == 0 {
		s.jsonError(w, http.StatusNotFound, store.ErrNotFound.Error())
		return
	}
	s.publishDeleted(removed)
	s.log.Info("eliminato", "id", removed[0].ID)
	writeJSON(w, http.StatusOK, api.NewPruneResult(removed))
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	stats, err := s.store.Stats()
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, api.Status{ServerInfo: s.info, Stats: stats})
}

func (s *Server) handlePrune(w http.ResponseWriter, r *http.Request) {
	var req api.PruneRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil {
		s.jsonError(w, http.StatusBadRequest, "JSON non valido: "+err.Error())
		return
	}
	if req.Before.IsZero() {
		req.Before = time.Now()
	}
	items, err := s.store.Prune(req.Before, req.DryRun)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !req.DryRun && len(items) > 0 {
		s.publishDeleted(items)
		s.log.Info("prune", "eliminati", len(items), "before", req.Before)
	}
	writeJSON(w, http.StatusOK, api.NewPruneResult(items))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (s *Server) jsonError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, api.Error{Error: msg})
}

func (s *Server) serverError(w http.ResponseWriter, err error) {
	s.log.Error("errore interno", "err", err)
	http.Error(w, "errore interno: "+err.Error(), http.StatusInternalServerError)
}
