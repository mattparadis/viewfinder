package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/mattparadis/viewfinder/internal/api"
	"github.com/mattparadis/viewfinder/internal/server"
	"github.com/mattparadis/viewfinder/internal/store"
)

// errOffline means nothing is listening at the server URL.
var errOffline = errors.New("server spento")

// backend is what ls, notes, rm, prune and status work on: the server if it is up, else the data directory.
type backend interface {
	List() ([]api.Item, error)
	Prune(before time.Time, dryRun bool) (api.PruneResult, error)
	Delete(id string) (api.PruneResult, error)
	Notes(id string) (api.Notes, error)
	ResolveNote(id, note string, resolved bool) error
}

// --- remote ------------------------------------------------------------------

type remote struct {
	base string
	http *http.Client
}

func newRemote(base string) *remote {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.DialContext = (&net.Dialer{Timeout: 3 * time.Second}).DialContext
	return &remote{base: strings.TrimRight(base, "/"), http: &http.Client{Transport: tr}}
}

func (c *remote) do(req *http.Request, out any) error {
	resp, err := c.http.Do(req)
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) {
			return errOffline
		}
		return fmt.Errorf("server non raggiungibile su %s: %w", c.base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e api.Error
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if json.Unmarshal(body, &e) == nil && e.Error != "" {
			return fmt.Errorf("%s", e.Error)
		}
		return fmt.Errorf("risposta %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func (c *remote) get(path string, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	return c.do(req, out)
}

func (c *remote) send(method, path string, in, out any) error {
	body, err := json.Marshal(in)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.do(req, out)
}

func (c *remote) Status() (api.Status, error) {
	var st api.Status
	err := c.get("/api/status", &st)
	return st, err
}

func (c *remote) List() ([]api.Item, error) {
	var items []api.Item
	err := c.get("/api/items", &items)
	return items, err
}

func (c *remote) Prune(before time.Time, dryRun bool) (api.PruneResult, error) {
	var res api.PruneResult
	err := c.send(http.MethodPost, "/api/prune", api.PruneRequest{Before: before, DryRun: dryRun}, &res)
	return res, err
}

func (c *remote) Delete(id string) (api.PruneResult, error) {
	var res api.PruneResult
	err := c.send(http.MethodDelete, "/api/items/"+url.PathEscape(id), struct{}{}, &res)
	return res, err
}

func (c *remote) Notes(id string) (api.Notes, error) {
	var n api.Notes
	err := c.get("/api/items/"+url.PathEscape(id)+"/notes", &n)
	return n, err
}

func (c *remote) ResolveNote(id, note string, resolved bool) error {
	path := "/api/items/" + url.PathEscape(id) + "/notes/" + url.PathEscape(note)
	return c.send(http.MethodPatch, path, store.NoteChange{Resolved: &resolved}, nil)
}

// pushFields are the metadata sent with a file.
type pushFields struct {
	Title, Note, Project, Host string
	New                        bool   // always create a new item
	Update                     string // replace the file of this item id
}

// Push streams r as a multipart upload, without buffering it in memory.
func (c *remote) Push(filename string, r io.Reader, f pushFields) (api.Item, error) {
	method, path := http.MethodPost, "/api/items"
	if f.Update != "" {
		method, path = http.MethodPut, "/api/items/"+url.PathEscape(f.Update)
	}
	newFlag := ""
	if f.New {
		newFlag = "1"
	}
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		err := func() error {
			// Fields first, then the file.
			for k, v := range map[string]string{"title": f.Title, "note": f.Note, "project": f.Project, "host": f.Host, "new": newFlag} {
				if v == "" {
					continue
				}
				if err := mw.WriteField(k, v); err != nil {
					return err
				}
			}
			h := textproto.MIMEHeader{}
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename="%s"`, escapeQuotes(filename)))
			h.Set("Content-Type", "application/octet-stream")
			part, err := mw.CreatePart(h)
			if err != nil {
				return err
			}
			if _, err := io.Copy(part, r); err != nil {
				return err
			}
			return mw.Close()
		}()
		pw.CloseWithError(err)
	}()

	req, err := http.NewRequest(method, c.base+path, pr)
	if err != nil {
		return api.Item{}, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	var item api.Item
	err = c.do(req, &item)
	pr.CloseWithError(err) // unblocks the writer if the server answered early
	return item, err
}

var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"", "\r", "", "\n", "")

func escapeQuotes(s string) string { return quoteEscaper.Replace(s) }

// isLocalURL reports whether the server URL points to this machine: only then may the CLI
// fall back to the data directory when the server is down.
func isLocalURL(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// --- local -------------------------------------------------------------------

type local struct {
	st *store.Store
}

// openLocal opens the data directory without creating it.
func openLocal(dir string) (*local, error) {
	if _, err := os.Stat(dir); err != nil {
		return nil, fmt.Errorf("cartella dati %s: %w", dir, err)
	}
	st, err := store.Open(dir)
	if err != nil {
		return nil, err
	}
	return &local{st: st}, nil
}

func (l *local) List() ([]api.Item, error) {
	items, err := l.st.List()
	out := make([]api.Item, len(items))
	for i, m := range items {
		out[i] = api.Item{Meta: m}
	}
	return out, err
}

func (l *local) Prune(before time.Time, dryRun bool) (api.PruneResult, error) {
	items, err := l.st.Prune(before, dryRun)
	return api.NewPruneResult(items), err
}

func (l *local) Delete(id string) (api.PruneResult, error) {
	items, err := l.st.Delete(id)
	if err == nil && len(items) == 0 {
		err = store.ErrNotFound
	}
	return api.NewPruneResult(items), err
}

func (l *local) Notes(id string) (api.Notes, error) {
	m, notes, err := l.st.Notes(id)
	if err != nil {
		return api.Notes{}, err
	}
	return api.NewNotes(m, notes), nil
}

func (l *local) ResolveNote(id, note string, resolved bool) error {
	_, _, err := l.st.UpdateNote(id, note, store.NoteChange{Resolved: &resolved})
	return err
}

// lastServerInfo reads server.json, written by the last server started on this data directory.
func lastServerInfo(dir string) (api.ServerInfo, bool) {
	data, err := os.ReadFile(filepath.Join(dir, server.ServerInfoFile))
	if err != nil {
		return api.ServerInfo{}, false
	}
	var info api.ServerInfo
	return info, json.Unmarshal(data, &info) == nil
}
