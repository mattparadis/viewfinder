package render

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mattparadis/viewfinder/internal/media"
	"github.com/mattparadis/viewfinder/internal/store"
)

func renderFile(t *testing.T, r *Renderer, name, content string) Body {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	m := store.Meta{Filename: name, Mime: media.DetectMime(name, []byte(content))}
	b, err := r.Render(m, path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestMarkdown(t *testing.T) {
	md := "# Titolo\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n- [x] fatto\n\n~~via~~\n\n<script>alert(1)</script>\n\n```go\nfunc main() {}\n```\n"
	got := string(renderFile(t, New(), "a.md", md).HTML)
	for _, want := range []string{"<h1", "<table>", `type="checkbox"`, "<del>via</del>", `class="chroma"`, `class="kd"`} {
		if !strings.Contains(got, want) {
			t.Errorf("markdown output lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "<script>") {
		t.Errorf("raw HTML must not pass through:\n%s", got)
	}
}

func TestCode(t *testing.T) {
	got := string(renderFile(t, New(), "main.go", "package main\n").HTML)
	if !strings.Contains(got, `class="chroma"`) || !strings.Contains(got, `class="kn"`) || strings.Contains(got, "style=") {
		t.Errorf("code output:\n%s", got)
	}
}

func TestPlainTextEscaped(t *testing.T) {
	got := string(renderFile(t, New(), "a.txt", "<b>ciao</b>").HTML)
	if got != `<pre class="plain">&lt;b&gt;ciao&lt;/b&gt;</pre>` {
		t.Errorf("text output: %s", got)
	}
}

func TestTruncated(t *testing.T) {
	r := New()
	r.maxBytes = 10
	b := renderFile(t, r, "a.txt", "riga1\nriga2\nriga3\n")
	if !b.Truncated || string(b.HTML) != `<pre class="plain">riga1
</pre>` {
		t.Errorf("truncated = %v, html %q", b.Truncated, b.HTML)
	}
}
