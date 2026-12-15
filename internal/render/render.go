// Package render turns text items (markdown, code, plain text) into HTML for the viewer.
package render

import (
	"bytes"
	"html/template"
	"io"
	"os"

	"github.com/alecthomas/chroma/v2"
	chromahtml "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer"
	"github.com/yuin/goldmark/util"

	"github.com/mattparadis/viewfinder/internal/media"
	"github.com/mattparadis/viewfinder/internal/store"
)

// MaxBytes is how much of a text file is rendered; the rest is left to the raw link.
const MaxBytes = 2 << 20

// StyleName is the chroma style used for code.
const StyleName = "github-dark"

// Body is a rendered text item.
type Body struct {
	HTML      template.HTML
	Truncated bool // the file was longer than MaxBytes
}

// Renderer holds the configured markdown and code formatters.
type Renderer struct {
	style     *chroma.Style
	code      *chromahtml.Formatter // files: with line numbers
	block     *chromahtml.Formatter // code blocks inside markdown
	markdown  goldmark.Markdown
	maxBytes  int64
	stylesCSS []byte
}

// New builds a Renderer.
func New() *Renderer {
	r := &Renderer{
		style:    styles.Get(StyleName),
		code:     chromahtml.New(chromahtml.WithClasses(true), chromahtml.WithLineNumbers(true)),
		block:    chromahtml.New(chromahtml.WithClasses(true)),
		maxBytes: MaxBytes,
	}
	// Raw HTML stays disabled (goldmark's default: html.WithUnsafe is not set).
	r.markdown = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithRendererOptions(renderer.WithNodeRenderers(
			util.Prioritized(&fencedCode{r: r}, 200), // overrides the default renderer (priority 1000)
		)),
	)
	var css bytes.Buffer
	r.code.WriteCSS(&css, r.style)
	r.stylesCSS = css.Bytes()
	return r
}

// CSS is the stylesheet for the chroma classes.
func (r *Renderer) CSS() []byte { return r.stylesCSS }

// Render reads the item's file and renders it according to its kind.
// Only markdown, code and text are rendered; other kinds return an empty Body.
func (r *Renderer) Render(m store.Meta, path string) (Body, error) {
	kind := m.Kind()
	if kind != media.Markdown && kind != media.Code && kind != media.Text {
		return Body{}, nil
	}
	src, truncated, err := readLimited(path, r.maxBytes)
	if err != nil {
		return Body{}, err
	}
	var buf bytes.Buffer
	switch kind {
	case media.Markdown:
		buf.WriteString(`<div class="md">`)
		if err := r.markdown.Convert(src, &buf); err != nil {
			return Body{}, err
		}
		buf.WriteString(`</div>`)
	case media.Code:
		lexer := codeLexer(m)
		if lexer == nil {
			plain(&buf, src)
		} else if err := r.highlight(&buf, r.code, lexer, src); err != nil {
			return Body{}, err
		}
	default:
		plain(&buf, src)
	}
	return Body{HTML: template.HTML(buf.String()), Truncated: truncated}, nil
}

func (r *Renderer) highlight(w io.Writer, f *chromahtml.Formatter, lexer chroma.Lexer, src []byte) error {
	it, err := chroma.Coalesce(lexer).Tokenise(nil, string(src))
	if err != nil {
		return err
	}
	return f.Format(w, r.style, it)
}

func codeLexer(m store.Meta) chroma.Lexer {
	if l := media.LexerFor(m.Filename); l != nil {
		return l
	}
	if l := lexers.MatchMimeType(baseMime(m.Mime)); l != nil {
		return l
	}
	switch baseMime(m.Mime) {
	case "text/x-diff":
		return lexers.Get("diff")
	case "application/json", "application/x-ndjson":
		return lexers.Get("json")
	}
	return nil
}

func baseMime(m string) string {
	if i := bytes.IndexByte([]byte(m), ';'); i >= 0 {
		return m[:i]
	}
	return m
}

func plain(buf *bytes.Buffer, src []byte) {
	buf.WriteString(`<pre class="plain">`)
	template.HTMLEscape(buf, src)
	buf.WriteString(`</pre>`)
}

// readLimited reads up to max bytes; when the file is longer it cuts at the last newline.
func readLimited(path string, max int64) ([]byte, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	src, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(src)) <= max {
		return src, false, nil
	}
	src = src[:max]
	if i := bytes.LastIndexByte(src, '\n'); i > 0 {
		src = src[:i+1]
	}
	return src, true, nil
}

// fencedCode renders ``` blocks with chroma, using the same classes as code files.
type fencedCode struct{ r *Renderer }

func (fc *fencedCode) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, fc.render)
}

func (fc *fencedCode) render(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.FencedCodeBlock)
	var code bytes.Buffer
	for i := 0; i < n.Lines().Len(); i++ {
		line := n.Lines().At(i)
		code.Write(line.Value(source))
	}
	var lexer chroma.Lexer
	if lang := n.Language(source); len(lang) > 0 {
		lexer = lexers.Get(string(lang))
	}
	if lexer == nil {
		w.WriteString(`<pre class="chroma"><code>`)
		template.HTMLEscape(w, code.Bytes())
		w.WriteString("</code></pre>\n")
		return ast.WalkSkipChildren, nil
	}
	if err := fc.r.highlight(w, fc.r.block, lexer, code.Bytes()); err != nil {
		return ast.WalkStop, err
	}
	return ast.WalkSkipChildren, nil
}
