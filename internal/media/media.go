// Package media decides the MIME type of an uploaded file and how it should be shown.
package media

import (
	"mime"
	"net/http"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// Kind is how an item is rendered in the page.
type Kind string

const (
	Image    Kind = "image"
	Video    Kind = "video"
	Audio    Kind = "audio"
	PDF      Kind = "pdf"
	HTML     Kind = "html"
	Markdown Kind = "markdown"
	Code     Kind = "code"
	Text     Kind = "text"
	Other    Kind = "other"
)

// Kinds lists every kind in display order.
var Kinds = []Kind{Image, Video, Audio, PDF, HTML, Markdown, Code, Text, Other}

// Label is the Italian plural used in status output.
func (k Kind) Label() string {
	switch k {
	case Image:
		return "immagini"
	case Video:
		return "video"
	case Audio:
		return "audio"
	case PDF:
		return "PDF"
	case HTML:
		return "HTML"
	case Markdown:
		return "markdown"
	case Code:
		return "codice"
	case Text:
		return "testo"
	}
	return "altro"
}

// byExt covers extensions that the system MIME table gets wrong or does not know.
// It takes precedence over mime.TypeByExtension so results do not depend on the machine.
var byExt = map[string]string{
	".png":      "image/png",
	".jpg":      "image/jpeg",
	".jpeg":     "image/jpeg",
	".gif":      "image/gif",
	".webp":     "image/webp",
	".avif":     "image/avif",
	".svg":      "image/svg+xml",
	".bmp":      "image/bmp",
	".ico":      "image/x-icon",
	".mp4":      "video/mp4",
	".m4v":      "video/mp4",
	".webm":     "video/webm",
	".mov":      "video/quicktime",
	".mkv":      "video/x-matroska",
	".ogv":      "video/ogg",
	".mp3":      "audio/mpeg",
	".m4a":      "audio/mp4",
	".wav":      "audio/wav",
	".ogg":      "audio/ogg",
	".oga":      "audio/ogg",
	".opus":     "audio/ogg",
	".flac":     "audio/flac",
	".pdf":      "application/pdf",
	".html":     "text/html; charset=utf-8",
	".htm":      "text/html; charset=utf-8",
	".md":       "text/markdown; charset=utf-8",
	".markdown": "text/markdown; charset=utf-8",
	".txt":      "text/plain; charset=utf-8",
	".log":      "text/plain; charset=utf-8",
	".csv":      "text/csv; charset=utf-8",
	".json":     "application/json",
	".jsonl":    "application/x-ndjson",
	".diff":     "text/x-diff; charset=utf-8",
	".patch":    "text/x-diff; charset=utf-8",
}

// DetectMime returns the MIME type for a file, from its name first and its first bytes after.
func DetectMime(filename string, head []byte) string {
	ext := strings.ToLower(filepath.Ext(filename))
	if m, ok := byExt[ext]; ok {
		return m
	}
	// Source code: the system table often maps e.g. .ts to video/mp2t; chroma knows better.
	if LexerFor(filename) != nil {
		return "text/plain; charset=utf-8"
	}
	if ext != "" {
		if m := mime.TypeByExtension(ext); m != "" {
			return m
		}
	}
	m := http.DetectContentType(head)
	if m == "application/octet-stream" && len(head) > 0 && utf8.Valid(trimPartialRune(head)) {
		return "text/plain; charset=utf-8"
	}
	return m
}

// KindOf decides how an item with this name and MIME type is rendered.
func KindOf(filename, mimeType string) Kind {
	base, _, _ := mime.ParseMediaType(mimeType)
	if base == "" {
		base = mimeType
	}
	switch {
	case strings.HasPrefix(base, "image/"):
		return Image
	case strings.HasPrefix(base, "video/"):
		return Video
	case strings.HasPrefix(base, "audio/"):
		return Audio
	case base == "application/pdf":
		return PDF
	case base == "text/html":
		return HTML
	case base == "text/markdown":
		return Markdown
	case base == "application/json", base == "application/x-ndjson", base == "text/x-diff":
		return Code
	}
	if LexerFor(filename) != nil {
		return Code
	}
	if strings.HasPrefix(base, "text/") || strings.HasSuffix(base, "+xml") || strings.HasSuffix(base, "+json") ||
		base == "application/xml" || base == "application/javascript" {
		return Text
	}
	return Other
}

// LexerFor returns the chroma lexer for a file name, ignoring the generic plain-text one.
func LexerFor(filename string) chroma.Lexer {
	l := lexers.Match(filepath.Base(filename))
	if l == nil {
		return nil
	}
	name := strings.ToLower(l.Config().Name)
	if name == "plaintext" || name == "text only" || name == "plain text" {
		return nil
	}
	return l
}

// trimPartialRune drops a multi-byte character cut in half at the end of a sniff buffer.
func trimPartialRune(b []byte) []byte {
	for i := 0; i < utf8.UTFMax && len(b) > 0; i++ {
		r, size := utf8.DecodeLastRune(b)
		if r != utf8.RuneError || size != 1 {
			return b
		}
		b = b[:len(b)-1]
	}
	return b
}
