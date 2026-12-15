package server

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mattparadis/viewfinder/internal/api"
	"github.com/mattparadis/viewfinder/internal/store"
)

func newTestServer(t *testing.T) (*httptest.Server, *Server) {
	t.Helper()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(api.ServerInfo{Addr: "127.0.0.1:8790", PublicURL: "https://pub.example", MaxUpload: 1 << 20}, st,
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(func() { s.hub.close(); ts.Close() })
	return ts, s
}

func push(t *testing.T, base, filename, content, title string) api.Item {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	mw.WriteField("title", title)
	mw.WriteField("project", "proj")
	fw, _ := mw.CreateFormFile("file", filename)
	io.WriteString(fw, content)
	mw.Close()
	resp, err := http.Post(base+"/api/items", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("push: %s %s", resp.Status, b)
	}
	var item api.Item
	json.NewDecoder(resp.Body).Decode(&item)
	return item
}

func TestPushListRawDelete(t *testing.T) {
	ts, _ := newTestServer(t)

	// Subscribe to SSE before pushing.
	resp, err := http.Get(ts.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	events := bufio.NewReader(resp.Body)
	nextEvent := func() string {
		t.Helper()
		done := make(chan string, 1)
		go func() {
			for {
				line, err := events.ReadString('\n')
				if err != nil {
					done <- "error: " + err.Error()
					return
				}
				if strings.HasPrefix(line, "event: ") {
					done <- strings.TrimSpace(strings.TrimPrefix(line, "event: "))
					return
				}
			}
		}()
		select {
		case e := <-done:
			return e
		case <-time.After(2 * time.Second):
			t.Fatal("no SSE event")
			return ""
		}
	}

	item := push(t, ts.URL, "pagina.html", "<h1>ciao</h1>", "una pagina")
	if item.URL != "https://pub.example/i/"+item.ID || item.Title != "una pagina" || item.Project != "proj" {
		t.Errorf("item = %+v", item)
	}
	if e := nextEvent(); e != "added" {
		t.Errorf("event = %q, want added", e)
	}

	var items []api.Item
	r, _ := http.Get(ts.URL + "/api/items")
	json.NewDecoder(r.Body).Decode(&items)
	r.Body.Close()
	if len(items) != 1 || items[0].ID != item.ID {
		t.Fatalf("list = %+v", items)
	}

	r, _ = http.Get(ts.URL + "/raw/" + item.ID)
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(b) != "<h1>ciao</h1>" ||
		!strings.HasPrefix(r.Header.Get("Content-Type"), "text/html") ||
		r.Header.Get("X-Content-Type-Options") != "nosniff" ||
		r.Header.Get("Content-Security-Policy") != "sandbox allow-scripts" {
		t.Errorf("raw: %q %v", b, r.Header)
	}

	// Page fragment: the HTML item goes in a sandboxed iframe without allow-same-origin.
	req, _ := http.NewRequest("GET", ts.URL+"/i/"+item.ID, nil)
	req.Header.Set("HX-Request", "true")
	r, _ = http.DefaultClient.Do(req)
	b, _ = io.ReadAll(r.Body)
	r.Body.Close()
	if !strings.Contains(string(b), `sandbox="allow-scripts"`) || strings.Contains(string(b), "allow-same-origin") {
		t.Errorf("fragment: %s", b)
	}

	// A cross-origin browser request cannot delete.
	req, _ = http.NewRequest("DELETE", ts.URL+"/api/items/"+item.ID, nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	r, _ = http.DefaultClient.Do(req)
	r.Body.Close()
	if r.StatusCode != http.StatusForbidden {
		t.Errorf("cross-site delete: %s", r.Status)
	}

	req, _ = http.NewRequest("DELETE", ts.URL+"/api/items/"+item.ID, nil)
	r, _ = http.DefaultClient.Do(req)
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Errorf("delete: %s", r.Status)
	}
	if e := nextEvent(); e != "deleted" {
		t.Errorf("event = %q, want deleted", e)
	}
	r, _ = http.Get(ts.URL + "/raw/" + item.ID)
	r.Body.Close()
	if r.StatusCode != http.StatusNotFound {
		t.Errorf("raw after delete: %s", r.Status)
	}
}

func TestPushTooLarge(t *testing.T) {
	ts, s := newTestServer(t)
	s.info.MaxUpload = 10
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "big.bin")
	fw.Write(make([]byte, 100))
	mw.Close()
	resp, err := http.Post(ts.URL+"/api/items", mw.FormDataContentType(), &body)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("status = %s", resp.Status)
	}
}

func TestPruneDryRun(t *testing.T) {
	ts, _ := newTestServer(t)
	push(t, ts.URL, "a.txt", "aaa", "")
	push(t, ts.URL, "b.txt", "bb", "")
	prune := func(dry bool) api.PruneResult {
		body, _ := json.Marshal(api.PruneRequest{Before: time.Now(), DryRun: dry})
		r, err := http.Post(ts.URL+"/api/prune", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var res api.PruneResult
		json.NewDecoder(r.Body).Decode(&res)
		return res
	}
	if res := prune(true); res.Count != 2 || res.Bytes != 5 {
		t.Errorf("dry run = %+v", res)
	}
	if res := prune(false); res.Count != 2 {
		t.Errorf("prune = %+v", res)
	}
	if res := prune(true); res.Count != 0 {
		t.Errorf("after prune = %+v", res)
	}
}

func upload(t *testing.T, method, url, filename, content string, fields map[string]string) (int, api.Item) {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for k, v := range fields {
		mw.WriteField(k, v)
	}
	fw, _ := mw.CreateFormFile("file", filename)
	io.WriteString(fw, content)
	mw.Close()
	req, _ := http.NewRequest(method, url, &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var item api.Item
	json.NewDecoder(resp.Body).Decode(&item)
	return resp.StatusCode, item
}

func TestPushSameNameUpdates(t *testing.T) {
	ts, _ := newTestServer(t)
	f := map[string]string{"project": "proj", "host": "box"}

	code, first := upload(t, "POST", ts.URL+"/api/items", "chart.png", "v1", f)
	if code != http.StatusCreated || first.Replaced {
		t.Fatalf("first push: %d %+v", code, first)
	}
	code, second := upload(t, "POST", ts.URL+"/api/items", "chart.png", "v2!", f)
	if code != http.StatusOK || !second.Replaced || second.ID != first.ID || second.Rev() != 2 || second.Size != 3 {
		t.Fatalf("same-name push: %d %+v", code, second)
	}

	// Another project, or new=1: separate items.
	_, other := upload(t, "POST", ts.URL+"/api/items", "chart.png", "x", map[string]string{"project": "altro", "host": "box"})
	_, forced := upload(t, "POST", ts.URL+"/api/items", "chart.png", "y", map[string]string{"project": "proj", "host": "box", "new": "1"})
	if other.ID == first.ID || forced.ID == first.ID || other.Replaced || forced.Replaced {
		t.Errorf("expected new items: other %s forced %s first %s", other.ID, forced.ID, first.ID)
	}

	// Explicit update by id, with another name.
	code, third := upload(t, "PUT", ts.URL+"/api/items/"+first.ID, "chart.svg", "<svg/>", nil)
	if code != http.StatusOK || third.ID != first.ID || third.Rev() != 3 || third.Filename != "chart.svg" {
		t.Errorf("PUT: %d %+v", code, third)
	}
	if code, _ := upload(t, "PUT", ts.URL+"/api/items/20990101-000000-0000", "a.txt", "a", nil); code != http.StatusNotFound {
		t.Errorf("PUT unknown id: %d", code)
	}

	// Raw URL carries the version; the file served is the new one.
	r, _ := http.Get(ts.URL + "/raw/" + first.ID + "?v=3")
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	if string(b) != "<svg/>" || r.Header.Get("Content-Type") != "image/svg+xml" {
		t.Errorf("raw after update: %q %s", b, r.Header.Get("Content-Type"))
	}

	// The item on screen checks its version.
	check := func(v string) int {
		req, _ := http.NewRequest("GET", ts.URL+"/i/"+first.ID+"/check?follow=0&v="+v, nil)
		req.Header.Set("HX-Request", "true")
		r, _ := http.DefaultClient.Do(req)
		r.Body.Close()
		return r.StatusCode
	}
	if c := check("3"); c != http.StatusNoContent {
		t.Errorf("check current version: %d", c)
	}
	if c := check("2"); c != http.StatusOK {
		t.Errorf("check old version: %d", c)
	}
}

func TestUpdatedEvent(t *testing.T) {
	ts, _ := newTestServer(t)
	f := map[string]string{"project": "proj"}
	upload(t, "POST", ts.URL+"/api/items", "a.txt", "1", f)

	resp, err := http.Get(ts.URL + "/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	lines := make(chan string, 16)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	upload(t, "POST", ts.URL+"/api/items", "a.txt", "2", f)
	deadline := time.After(2 * time.Second)
	for {
		select {
		case l := <-lines:
			if l == "event: updated" {
				return
			}
			if l == "event: added" {
				t.Fatal("got added, want updated")
			}
		case <-deadline:
			t.Fatal("no updated event")
		}
	}
}
