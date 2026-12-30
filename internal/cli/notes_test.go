package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mattparadis/viewfinder/internal/api"
	"github.com/mattparadis/viewfinder/internal/server"
	"github.com/mattparadis/viewfinder/internal/store"
)

// TestNotes runs the same commands through the server and, with the server down, on the data directory.
func TestNotes(t *testing.T) {
	for _, mode := range []string{"server", "local"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			st, err := store.Open(dir)
			if err != nil {
				t.Fatal(err)
			}
			h, err := server.New(api.ServerInfo{}, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
			if err != nil {
				t.Fatal(err)
			}
			ts := httptest.NewServer(h.Handler())
			defer ts.Close()
			if mode == "local" {
				ts.Close() // nothing listens at that URL any more
			}
			env := map[string]string{"VIEWFINDER_URL": ts.URL, "VIEWFINDER_DATA": dir}
			run := func(want int, args ...string) string {
				t.Helper()
				var out, errs bytes.Buffer
				a := &App{Stdout: &out, Stderr: &errs, Getenv: func(k string) string { return env[k] }, Now: time.Now}
				if code := a.Run(args); code != want {
					t.Fatalf("%v: exit %d, want %d\n%s%s", args, code, want, &out, &errs)
				}
				return out.String() + errs.String()
			}

			m, err := st.Add(store.Meta{Filename: "spec.md", Title: "La spec"}, strings.NewReader("x"), 0)
			if err != nil {
				t.Fatal(err)
			}
			if out := run(0, "notes", m.ID); !strings.Contains(out, "nessun commento aperto") {
				t.Errorf("no notes: %s", out)
			}
			_, a, _ := st.AddNote(m.ID, store.Note{Text: "troppo\npoco", Quote: "10", Prefix: "costa ", Suffix: " euro", Section: "Costi"})
			_, b, _ := st.AddNote(m.ID, store.Note{Text: "via", Quote: "riga uno\nriga \x1b[31mdue"})
			staged, _ := st.Stage("spec.md", strings.NewReader("y"), 0)
			if _, err := staged.Replace(m.ID, store.Meta{}); err != nil {
				t.Fatal(err)
			}

			out := run(0, "notes", "https://host.example/i/"+m.ID)
			for _, want := range []string{"spec.md «La spec», v2: 2 commenti aperti", "[" + a.ID + "] sezione «Costi» (scritto sulla v1, ora è la v2",
				"  > 10\n", "costa ⟦10⟧ euro", "    troppo\n    poco\n", "  > riga uno\n  > riga [31mdue\n"} {
				if !strings.Contains(out, want) {
					t.Errorf("missing %q in:\n%s", want, out)
				}
			}
			if out := run(0, "ls"); !strings.Contains(out, "[2 commenti aperti]") {
				t.Errorf("ls: %s", out)
			}

			run(0, "notes", "resolve", m.ID, a.ID)
			if out := run(0, "notes", m.ID); strings.Contains(out, a.ID) || !strings.Contains(out, b.ID) || !strings.Contains(out, "1 risolto (--all") {
				t.Errorf("after resolve:\n%s", out)
			}
			if out := run(0, "notes", m.ID, "--all"); !strings.Contains(out, "RISOLTO") {
				t.Errorf("--all:\n%s", out)
			}
			var res api.Notes
			if err := json.Unmarshal([]byte(run(0, "notes", "--json", m.ID)), &res); err != nil || len(res.Notes) != 1 || res.Open != 1 || res.Rev != 2 {
				t.Errorf("--json: %+v, %v", res, err)
			}
			run(0, "notes", "reopen", m.ID, a.ID)
			if m, _ := st.Get(m.ID); m.OpenNotes != 2 {
				t.Errorf("open after reopen = %d", m.OpenNotes)
			}

			// One wrong note does not stop the others.
			if out := run(1, "notes", "resolve", m.ID, "zzzz", a.ID, b.ID); !strings.Contains(out, "zzzz: commento non trovato") {
				t.Errorf("unknown note: %s", out)
			}
			if out := run(0, "ls"); strings.Contains(out, "comment") {
				t.Errorf("ls with no open notes: %s", out)
			}
			run(2, "notes")
			run(2, "notes", "resolve", m.ID)
			run(1, "notes", "spec.md")
			run(1, "notes", "20990101-000000-0000")
		})
	}
}
