package server

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/mattparadis/viewfinder/internal/store"
)

// annotator serves an HTML item with the annotation bridge injected, for the viewer's iframe only:
// the page runs in an opaque origin, so the viewer can reach its text only through postMessage.
// The stored file, the plain raw URL and downloads are untouched.
type annotator struct {
	script []byte // <script>…</script>
	hash   string // of script: a new viewfinder must not find an old bridge in the browser cache
}

// maxPrologue is how far into the file the doctype is looked for.
const maxPrologue = 1 << 20

func newAnnotator(files fs.FS) (*annotator, error) {
	var b bytes.Buffer
	b.WriteString("<script>")
	for _, name := range []string{"static/anchor.js", "static/marks.js", "static/bridge.js"} {
		src, err := fs.ReadFile(files, name)
		if err != nil {
			return nil, err
		}
		// Inlined in HTML, these would end the script early or swallow the page after it.
		low := bytes.ToLower(src)
		if bytes.Contains(low, []byte("</script")) || bytes.Contains(low, []byte("<!--")) {
			return nil, fmt.Errorf("%s: contains </script or <!--, cannot be inlined", name)
		}
		b.Write(src)
		b.WriteByte('\n')
	}
	b.WriteString("</script>")
	return &annotator{script: b.Bytes(), hash: fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))[:16]}, nil
}

// serve writes the file with the script inserted, streaming it. The other headers are already set.
func (a *annotator) serve(w http.ResponseWriter, r *http.Request, m store.Meta, f *os.File) error {
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	h := w.Header()
	etag := fmt.Sprintf(`"%s-%d-%s"`, m.ID, m.Active().UnixNano(), a.hash)
	h.Set("ETag", etag)
	h.Set("Cache-Control", "private, no-cache")
	if strings.Contains(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return nil
	}
	head := make([]byte, maxPrologue)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return err
	}
	head = head[:n]
	at, script := injectionPoint(head), a.script
	if at < 0 {
		at, script = 0, nil
	}
	h.Set("Content-Length", strconv.FormatInt(fi.Size()+int64(len(script)), 10))
	_, err = io.Copy(w, io.MultiReader(bytes.NewReader(head[:at]), bytes.NewReader(script), bytes.NewReader(head[at:]), f))
	return err
}

// injectionPoint is where the script goes: right after the doctype, or after the comments and spaces
// that open a document without one. Earlier would switch the page to quirks mode. Later is not
// needed: the parser opens html and head by itself, and still merges the attributes of an <html> tag
// that follows. There the script also comes before any CSP the page sets with <meta>, which would block it.
// It returns -1 when the script cannot be inserted (UTF-16, or a comment that never ends).
func injectionPoint(b []byte) int {
	if bytes.HasPrefix(b, []byte{0xff, 0xfe}) || bytes.HasPrefix(b, []byte{0xfe, 0xff}) {
		return -1
	}
	i := 0
	if bytes.HasPrefix(b, []byte("\xef\xbb\xbf")) {
		i = 3
	}
	for {
		for i < len(b) && strings.IndexByte(" \t\r\n\f", b[i]) >= 0 {
			i++
		}
		rest := b[i:]
		var end int
		switch {
		case bytes.HasPrefix(rest, []byte("<!-->")):
			end = 5
		case bytes.HasPrefix(rest, []byte("<!--->")):
			end = 6
		case bytes.HasPrefix(rest, []byte("<!--")):
			end = 0
			for _, closing := range []string{"-->", "--!>"} {
				if j := bytes.Index(rest[4:], []byte(closing)); j >= 0 && (end == 0 || 4+j+len(closing) < end) {
					end = 4 + j + len(closing)
				}
			}
		case bytes.HasPrefix(rest, []byte("<!")), bytes.HasPrefix(rest, []byte("<?")): // <?xml …?> is a comment in HTML
			end = bytes.IndexByte(rest, '>') + 1
		default:
			return i
		}
		if end == 0 {
			return -1
		}
		i += end
		if len(rest) >= 9 && strings.EqualFold(string(rest[:9]), "<!doctype") {
			return i
		}
	}
}
