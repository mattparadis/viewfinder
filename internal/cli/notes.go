package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mattparadis/viewfinder/internal/api"
	"github.com/mattparadis/viewfinder/internal/store"
)

// shortQuote is the length under which a quote is printed with its context: "10" alone
// does not tell the agent which one.
const shortQuote = 40

// notes reads the human's comments, or marks them resolved. There is deliberately no command to
// write one: comments come only from the page.
func (a *App) notes(args []string) error {
	if len(args) > 0 && (args[0] == "resolve" || args[0] == "reopen") {
		return a.resolveNotes(args[0], args[1:])
	}
	fs := a.flags("notes")
	all := fs.Bool("all", false, "anche i commenti risolti")
	asJSON := fs.Bool("json", false, "stampa JSON")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		fmt.Fprintln(a.Stderr, "uso: viewfinder notes ID [--all] [--json]\n     viewfinder notes resolve|reopen ID COMMENTO...")
		return errUsage
	}
	id := itemID(pos[0])
	if id == "" {
		return fmt.Errorf("%q non è un id né l'URL di un elemento", pos[0])
	}
	b, _, err := a.backend()
	if err != nil {
		return err
	}
	res, err := b.Notes(id)
	if err != nil {
		return err
	}
	resolved := len(res.Notes) - res.Open
	if !*all {
		open := []store.Note{}
		for _, n := range res.Notes {
			if n.Open() {
				open = append(open, n)
			}
		}
		res.Notes = open
	}
	if *asJSON {
		enc := json.NewEncoder(a.Stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	printNotes(a.Stdout, res, resolved)
	return nil
}

func printNotes(w io.Writer, res api.Notes, resolved int) {
	count := "nessun commento aperto"
	if res.Open > 0 {
		count = plural(res.Open, "commento aperto", "commenti aperti")
	}
	if resolved > 0 {
		count += fmt.Sprintf(", %s", plural(resolved, "risolto", "risolti"))
		if len(res.Notes) == res.Open {
			count += " (--all per vederli)"
		}
	}
	name := res.Filename
	if res.Title != res.Filename {
		name += " «" + res.Title + "»"
	}
	fmt.Fprintf(w, "%s, v%d: %s\n", printable(name), res.Rev, count)

	for _, n := range res.Notes {
		head := "[" + n.ID + "]"
		if n.Section != "" {
			head += " sezione «" + printable(n.Section) + "»"
		}
		if n.Rev < res.Rev {
			head += fmt.Sprintf(" (scritto sulla v%d, ora è la v%d: il testo può essere cambiato)", n.Rev, res.Rev)
		}
		if !n.Open() {
			head += " RISOLTO"
		}
		fmt.Fprintf(w, "\n%s\n%s\n", head, indent("  > ", n.Quote))
		if utf8.RuneCountInString(n.Quote) < shortQuote && n.Prefix+n.Suffix != "" {
			context := strings.Join(strings.Fields(n.Prefix+"⟦"+n.Quote+"⟧"+n.Suffix), " ")
			fmt.Fprintf(w, "  contesto: …%s…\n", printable(context))
		}
		fmt.Fprintf(w, "  commento:\n%s\n", indent("    ", n.Text))
	}
	if res.Open > 0 {
		fmt.Fprintf(w, "\nDopo averli sistemati: viewfinder notes resolve %s COMMENTO...\n", res.Item)
	}
}

func (a *App) resolveNotes(cmd string, args []string) error {
	fs := a.flags("notes " + cmd)
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) < 2 {
		fmt.Fprintf(a.Stderr, "uso: viewfinder notes %s ID COMMENTO...\n", cmd)
		return errUsage
	}
	id := itemID(pos[0])
	if id == "" {
		return fmt.Errorf("%q non è un id né l'URL di un elemento", pos[0])
	}
	b, _, err := a.backend()
	if err != nil {
		return err
	}
	done := "risolto"
	if cmd == "reopen" {
		done = "riaperto"
	}
	var failed error
	for _, note := range pos[1:] {
		if err := b.ResolveNote(id, note, cmd == "resolve"); err != nil {
			fmt.Fprintf(a.Stderr, "%s: %v\n", note, err)
			failed = errors.New("alcuni commenti non sono stati aggiornati")
			continue
		}
		fmt.Fprintf(a.Stdout, "%s %s\n", done, note)
	}
	return failed
}

// printable drops control characters: a quote comes from the text of a pushed file,
// and must not be able to drive the terminal.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, s)
}

func indent(prefix, s string) string {
	return prefix + strings.ReplaceAll(printable(s), "\n", "\n"+prefix)
}
