package server

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mattparadis/viewfinder/internal/api"
	"github.com/mattparadis/viewfinder/internal/store"
)

// call sends a JSON request and decodes the answer into out, if any.
func call(t *testing.T, method, url, body string, out any, header ...string) int {
	t.Helper()
	req, _ := http.NewRequest(method, url, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	if out != nil {
		if err := json.NewDecoder(r.Body).Decode(out); err != nil {
			t.Fatal(err)
		}
	}
	return r.StatusCode
}

func TestNotesAPI(t *testing.T) {
	ts, _ := newTestServer(t)
	item := push(t, ts.URL, "a.md", "# Titolo\n\nciao mondo", "")
	base := ts.URL + "/api/items/" + item.ID + "/notes"

	resp, err := http.Get(ts.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	events := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if sc.Text() == "event: notes" && sc.Scan() {
				events <- strings.TrimPrefix(sc.Text(), "data: ")
			}
		}
	}()
	wantEvent := func(open string) {
		t.Helper()
		select {
		case e := <-events:
			if want := `{"id":"` + item.ID + `","open":` + open + `}`; e != want {
				t.Errorf("event = %s, want %s", e, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("no notes event")
		}
	}

	var res api.Notes
	if c := call(t, "GET", base, "", &res); c != http.StatusOK || res.Notes == nil || len(res.Notes) != 0 || res.Rev != 1 {
		t.Errorf("empty list: %d %+v", c, res)
	}
	var n store.Note
	body := `{"text":"perché?","quote":"mondo","prefix":"ciao ","suffix":"","section":"Titolo","rev":1}`
	if c := call(t, "POST", base, body, &n); c != http.StatusCreated || n.Text != "perché?" || n.Section != "Titolo" || n.ID == "" {
		t.Fatalf("create: %d %+v", c, n)
	}
	wantEvent("1")
	if c := call(t, "PATCH", base+"/"+n.ID, `{"resolved":true}`, &n); c != http.StatusOK || n.ResolvedAt == nil || n.Text != "perché?" {
		t.Errorf("resolve: %d %+v", c, n)
	}
	wantEvent("0")
	if c := call(t, "PATCH", base+"/"+n.ID, `{}`, nil); c != http.StatusBadRequest {
		t.Errorf("empty patch: %d", c)
	}
	id := n.ID
	n = store.Note{}
	if c := call(t, "PATCH", base+"/"+id, `{"resolved":false,"text":"altro"}`, &n); c != http.StatusOK || n.ResolvedAt != nil || n.Text != "altro" {
		t.Errorf("reopen: %d %+v", c, n)
	}
	wantEvent("1")

	// The count is in the list, and an update keeps the notes.
	var items []api.Item
	call(t, "GET", ts.URL+"/api/items", "", &items)
	if items[0].OpenNotes != 1 {
		t.Errorf("open_notes in the list = %d", items[0].OpenNotes)
	}
	upload(t, "POST", ts.URL+"/api/items", "a.md", "nuovo", map[string]string{"project": "proj"})
	call(t, "GET", base, "", &res)
	if res.Rev != 2 || res.Open != 1 || len(res.Notes) != 1 || res.Notes[0].Rev != 1 {
		t.Errorf("after update: %+v", res)
	}

	if c := call(t, "DELETE", base+"/"+id, "", nil); c != http.StatusOK {
		t.Errorf("delete: %d", c)
	}
	wantEvent("0")
	if c := call(t, "DELETE", base+"/"+id, "", nil); c != http.StatusNotFound {
		t.Errorf("second delete: %d", c)
	}
}

func TestNotesRefused(t *testing.T) {
	ts, _ := newTestServer(t)
	page := push(t, ts.URL, "a.html", "<p>ciao", "")
	image := push(t, ts.URL, "a.png", "x", "")
	const ok = `{"text":"t","quote":"q"}`
	notes := func(id string) string { return ts.URL + "/api/items/" + id + "/notes" }

	for _, c := range []struct {
		name, url, body string
		want            int
	}{
		{"image", notes(image.ID), ok, http.StatusUnprocessableEntity},
		{"unknown item", notes("20990101-000000-0000"), ok, http.StatusNotFound},
		{"no text", notes(page.ID), `{"quote":"q"}`, http.StatusBadRequest},
		{"no quote", notes(page.ID), `{"text":"t"}`, http.StatusBadRequest},
		{"not JSON", notes(page.ID), `text`, http.StatusBadRequest},
		{"huge", notes(page.ID), `{"text":"` + strings.Repeat("a", maxNoteBody) + `"}`, http.StatusRequestEntityTooLarge},
	} {
		var e api.Error
		if got := call(t, "POST", c.url, c.body, &e); got != c.want || e.Error == "" {
			t.Errorf("%s: %d %q, want %d", c.name, got, e.Error, c.want)
		}
	}

	// A pushed page (another origin for the browser) cannot write, change or delete notes.
	var n store.Note
	call(t, "POST", notes(page.ID), ok, &n)
	for _, method := range []string{"POST", "PATCH", "DELETE"} {
		url := notes(page.ID)
		if method != "POST" {
			url += "/" + n.ID
		}
		for _, h := range [][]string{{"Sec-Fetch-Site", "cross-site"}, {"Origin", "null"}} {
			if got := call(t, method, url, `{"text":"t","quote":"q","resolved":true}`, nil, h...); got != http.StatusForbidden {
				t.Errorf("%s with %v: %d", method, h, got)
			}
		}
	}
	var res api.Notes
	call(t, "GET", notes(page.ID), "", &res)
	if len(res.Notes) != 1 || !res.Notes[0].Open() {
		t.Errorf("notes changed: %+v", res.Notes)
	}
}

func TestAnnotatedHTML(t *testing.T) {
	ts, s := newTestServer(t)
	const src = "<!doctype html>\n<html lang=it><meta http-equiv=Content-Security-Policy content=\"script-src 'none'\"><p>ciao"
	item := push(t, ts.URL, "a.html", src, "")
	text := push(t, ts.URL, "a.txt", src, "")
	get := func(path string, header ...string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest("GET", ts.URL+path, nil)
		for i := 0; i < len(header); i += 2 {
			req.Header.Set(header[i], header[i+1])
		}
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, err := io.ReadAll(r.Body)
		if err != nil {
			t.Fatal(err)
		}
		return r, string(b)
	}

	for _, path := range []string{"/raw/" + item.ID, "/raw/" + item.ID + "?annotate=1&dl=1", "/raw/" + text.ID + "?annotate=1"} {
		if _, body := get(path); body != src {
			t.Errorf("%s is not the original file: %.80q", path, body)
		}
	}
	r, body := get("/raw/" + item.ID + "?annotate=1")
	if want := "<!doctype html>" + string(s.annotator.script) + strings.TrimPrefix(src, "<!doctype html>"); body != want {
		t.Errorf("annotated: %.200q", body)
	}
	if csp := r.Header.Get("Content-Security-Policy"); csp != "sandbox allow-scripts" {
		t.Errorf("CSP = %q", csp)
	}
	if r, _ := get("/raw/"+item.ID+"?annotate=1", "If-None-Match", r.Header.Get("ETag")); r.StatusCode != http.StatusNotModified {
		t.Errorf("conditional request: %s", r.Status)
	}

	// Files longer than the part searched for the doctype arrive whole.
	big := push(t, ts.URL, "big.html", src+strings.Repeat("x", maxPrologue-1000), "")
	if _, body := get("/raw/" + big.ID + "?annotate=1"); int64(len(body)) != big.Size+int64(len(s.annotator.script)) {
		t.Errorf("big file: %d bytes", len(body))
	}
}

func TestInjectionPoint(t *testing.T) {
	// The script goes where the | is.
	for _, c := range []string{
		"|",
		"|solo testo",
		"|<p>ciao</p>",
		"|<html><head></head></html>",
		"<!DOCTYPE html>|<html>",
		"\ufeff \n<!doctype html>|\n<p>",
		"<!-- salvata > da --> <!DOCTYPE html PUBLIC \"-//W3C//DTD HTML 4.01//EN\">|<html>",
		"<!-->|<p>-->",
		"<!-- a --!>|<p>-->",
		"<?xml version=\"1.0\"?>\n<!DOCTYPE html>|<html>",
		"<!-- niente doctype -->\n|<html>",
	} {
		want := strings.Index(c, "|")
		if got := injectionPoint([]byte(strings.Replace(c, "|", "", 1))); got != want {
			t.Errorf("%q: %d, want %d", c, got, want)
		}
	}
	for _, c := range []string{"<!-- mai chiuso <p>", "\xff\xfe<\x00p\x00>\x00", "<!doctype html"} {
		if got := injectionPoint([]byte(c)); got != -1 {
			t.Errorf("%q: %d, want -1", c, got)
		}
	}
}
