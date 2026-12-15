package media

import "testing"

func TestKind(t *testing.T) {
	cases := []struct {
		name string
		head string
		want Kind
	}{
		{"a.png", "", Image},
		{"a.svg", "<svg", Image},
		{"respiro.mp4", "", Video},
		{"a.webm", "", Video},
		{"a.mp3", "", Audio},
		{"doc.pdf", "%PDF-1.7", PDF},
		{"page.html", "<html>", HTML},
		{"README.md", "# hi", Markdown},
		{"main.go", "package main", Code},
		{"app.ts", "const x = 1", Code},
		{"data.json", "{}", Code},
		{"fix.diff", "--- a", Code},
		{"Makefile", "all:", Code},
		{"notes.txt", "ciao", Text},
		{"output.log", "ciao", Text},
		{"senza-estensione", "testo semplice è utf-8", Text},
		{"blob.bin", "\x00\x01\x02\xff", Other},
	}
	for _, c := range cases {
		m := DetectMime(c.name, []byte(c.head))
		if got := KindOf(c.name, m); got != c.want {
			t.Errorf("%s: mime %q kind %q, want %q", c.name, m, got, c.want)
		}
	}
}
