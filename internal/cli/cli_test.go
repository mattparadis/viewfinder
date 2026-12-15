package cli

import (
	"flag"
	"io"
	"strings"
	"testing"
)

func TestParseInterspersed(t *testing.T) {
	fs := flag.NewFlagSet("push", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	title := fs.String("title", "", "")
	note := fs.String("note", "", "")
	pos, err := parse(fs, []string{"--note", "n", "respiro.mp4", "--title", "Il respiro"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(pos, ",") != "respiro.mp4" || *title != "Il respiro" || *note != "n" {
		t.Errorf("pos=%v title=%q note=%q", pos, *title, *note)
	}
}

func TestParseStdinDash(t *testing.T) {
	fs := flag.NewFlagSet("push", flag.ContinueOnError)
	name := fs.String("name", "", "")
	pos, err := parse(fs, []string{"-", "--name", "out.json"})
	if err != nil || len(pos) != 1 || pos[0] != "-" || *name != "out.json" {
		t.Errorf("pos=%v name=%q err=%v", pos, *name, err)
	}
}

func TestIsLocalURL(t *testing.T) {
	for url, want := range map[string]bool{
		"http://127.0.0.1:8790":            true,
		"http://localhost:8790":            true,
		"http://[::1]:8790":                true,
		"https://host.example.ts.net:8443": false,
	} {
		if got := isLocalURL(url); got != want {
			t.Errorf("isLocalURL(%q) = %v", url, got)
		}
	}
}

func TestItemID(t *testing.T) {
	for in, want := range map[string]string{
		"20261215-143205-a3f9": "20261215-143205-a3f9",
		"https://host.example.ts.net:8443/i/20261215-143205-a3f9": "20261215-143205-a3f9",
		"http://127.0.0.1:8790/i/20261215-143205-a3f9/":           "20261215-143205-a3f9",
		"chart.png":             "",
		"https://host/i/../etc": "",
	} {
		if got := itemID(in); got != want {
			t.Errorf("itemID(%q) = %q, want %q", in, got, want)
		}
	}
}
