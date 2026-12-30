// Package cli implements the viewfinder commands.
package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/mattparadis/viewfinder/internal/api"
	"github.com/mattparadis/viewfinder/internal/format"
	"github.com/mattparadis/viewfinder/internal/media"
	"github.com/mattparadis/viewfinder/internal/server"
	"github.com/mattparadis/viewfinder/internal/store"
)

const (
	defaultAddr = "127.0.0.1:8790"
	defaultURL  = "http://" + defaultAddr
)

const usage = `viewfinder: mostra nel browser i file che un agente vuole farti vedere.

Uso:
  viewfinder serve  [--addr 127.0.0.1:8790] [--keep 168h] [--data DIR] [--public-url URL] [--max-upload 1GiB]
  viewfinder push   FILE [--title "..."] [--note "..."] [--new | --update ID]
                    stesso nome di file (e progetto) = aggiorna l'elemento; FILE = - legge da stdin (con --name)
  viewfinder ls     [-n 20]
  viewfinder notes  ID [--all] [--json]
                    i commenti scritti nella pagina su un elemento (senza --all solo quelli aperti)
  viewfinder notes  resolve|reopen ID COMMENTO...
  viewfinder status
  viewfinder prune  [-d N] [-n|--dry-run] [-y]
  viewfinder rm     ID...
  viewfinder version

Variabili d'ambiente:
  VIEWFINDER_URL         server usato dal CLI (default http://127.0.0.1:8790)
  VIEWFINDER_DATA        cartella dati (default $XDG_DATA_HOME/viewfinder)
  VIEWFINDER_PUBLIC_URL  default di --public-url
`

// App runs one command.
type App struct {
	Version string
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Getenv  func(string) string
	Now     func() time.Time
}

// Run executes the command line and returns the exit code.
func (a *App) Run(args []string) int {
	if len(args) == 0 {
		fmt.Fprint(a.Stderr, usage)
		return 2
	}
	cmds := map[string]func([]string) error{
		"serve":   a.serve,
		"push":    a.push,
		"ls":      a.ls,
		"notes":   a.notes,
		"status":  a.status,
		"prune":   a.prune,
		"rm":      a.rm,
		"version": a.version,
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(a.Stdout, usage)
		return 0
	case "--version", "-v":
		args[0] = "version"
	}
	cmd, ok := cmds[args[0]]
	if !ok {
		fmt.Fprintf(a.Stderr, "viewfinder: comando sconosciuto %q\n\n%s", args[0], usage)
		return 2
	}
	if err := cmd(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		if errors.Is(err, errUsage) {
			return 2
		}
		fmt.Fprintf(a.Stderr, "viewfinder %s: %v\n", args[0], err)
		return 1
	}
	return 0
}

var errUsage = errors.New("uso non valido")

// flags builds a FlagSet whose errors go to stderr.
func (a *App) flags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet("viewfinder "+name, flag.ContinueOnError)
	fs.SetOutput(a.Stderr)
	return fs
}

// parse accepts flags before and after positional arguments (push FILE --title x).
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, err
			}
			return nil, errUsage
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func (a *App) serverURL() string {
	if u := a.Getenv("VIEWFINDER_URL"); u != "" {
		return u
	}
	return defaultURL
}

func (a *App) dataDir() string {
	if d := a.Getenv("VIEWFINDER_DATA"); d != "" {
		return d
	}
	if x := a.Getenv("XDG_DATA_HOME"); x != "" {
		return filepath.Join(x, "viewfinder")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "viewfinder-data"
	}
	return filepath.Join(home, ".local", "share", "viewfinder")
}

// backend returns the server if it answers, else the data directory (only for a local URL).
func (a *App) backend() (backend, *api.Status, error) {
	r := newRemote(a.serverURL())
	st, err := r.Status()
	if err == nil {
		return r, &st, nil
	}
	if !errors.Is(err, errOffline) {
		return nil, nil, err
	}
	if !isLocalURL(a.serverURL()) {
		return nil, nil, fmt.Errorf("server spento su %s", a.serverURL())
	}
	l, err := openLocal(a.dataDir())
	if err != nil {
		return nil, nil, err
	}
	return l, nil, nil
}

// --- serve -------------------------------------------------------------------

func (a *App) serve(args []string) error {
	fs := a.flags("serve")
	addr := fs.String("addr", defaultAddr, "indirizzo di ascolto (solo loopback)")
	keep := fs.Duration("keep", 7*24*time.Hour, "elimina gli elementi più vecchi di così (0 = mai)")
	data := fs.String("data", a.dataDir(), "cartella dati")
	public := fs.String("public-url", a.Getenv("VIEWFINDER_PUBLIC_URL"), "URL pubblico (es. https://host.tailnet.ts.net:8443), usato nei link stampati da push")
	maxUpload := fs.String("max-upload", "1GiB", "dimensione massima di un file")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("argomenti inattesi: %v", pos)
	}
	max, err := format.ParseSize(*maxUpload)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(a.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx, server.Config{
		Addr:      *addr,
		DataDir:   *data,
		PublicURL: *public,
		Keep:      *keep,
		MaxUpload: max,
		Version:   a.Version,
	}, log)
}

// --- push --------------------------------------------------------------------

func (a *App) push(args []string) error {
	fs := a.flags("push")
	title := fs.String("title", "", "titolo (default: nome del file)")
	note := fs.String("note", "", "nota")
	name := fs.String("name", "", "nome del file, obbligatorio con FILE = -")
	update := fs.String("update", "", "aggiorna questo elemento (id o URL) invece di cercarlo per nome")
	isNew := fs.Bool("new", false, "crea sempre un elemento nuovo, anche se ne esiste uno con lo stesso nome")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) != 1 {
		fmt.Fprintln(a.Stderr, "uso: viewfinder push FILE [--title \"...\"] [--note \"...\"]")
		return errUsage
	}
	path := pos[0]
	if *update != "" && *isNew {
		return errors.New("--update e --new insieme non hanno senso")
	}
	target := ""
	if *update != "" {
		if target = itemID(*update); target == "" {
			return fmt.Errorf("--update: %q non è un id né l'URL di un elemento", *update)
		}
	}

	var src io.Reader
	filename := *name
	if path == "-" {
		if filename == "" {
			return errors.New("con FILE = - serve --name file.ext, per sapere il tipo")
		}
		src = a.Stdin
	} else {
		fi, err := os.Stat(path)
		if err != nil {
			return err
		}
		if fi.IsDir() {
			return fmt.Errorf("%s è una cartella", path)
		}
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		defer f.Close()
		src = f
		if filename == "" {
			filename = filepath.Base(path)
		}
	}

	project := ""
	if wd, err := os.Getwd(); err == nil {
		project = filepath.Base(wd)
	}
	host, _ := os.Hostname()

	r := newRemote(a.serverURL())
	item, err := r.Push(filename, src, pushFields{Title: *title, Note: *note, Project: project, Host: host, New: *isNew, Update: target})
	if errors.Is(err, errOffline) {
		return fmt.Errorf("nessun server su %s: avvialo con `viewfinder serve` (o `systemctl --user start viewfinder`)", a.serverURL())
	}
	if err != nil {
		return err
	}
	fmt.Fprintln(a.Stdout, item.URL)
	if item.Replaced {
		how := "stesso nome di file"
		if target != "" {
			how = "--update"
		}
		fmt.Fprintf(a.Stderr, "aggiornato l'elemento esistente %s (%s): ora è alla v%d; usa --new per un elemento separato\n", item.ID, how, item.Rev())
	}
	if item.OpenNotes > 0 {
		fmt.Fprintf(a.Stderr, "ha %s: leggi con `viewfinder notes %s`, chiudi quelli sistemati con `viewfinder notes resolve %s COMMENTO...`\n",
			plural(item.OpenNotes, "commento aperto", "commenti aperti"), item.ID, item.ID)
	}
	return nil
}

// itemID extracts an item id from an id or from an item URL (.../i/<id>).
func itemID(s string) string {
	s = strings.TrimRight(strings.TrimSpace(s), "/")
	if i := strings.LastIndex(s, "/i/"); i >= 0 {
		s = s[i+3:]
	}
	if store.ValidID(s) {
		return s
	}
	return ""
}

// --- ls ----------------------------------------------------------------------

func (a *App) ls(args []string) error {
	fs := a.flags("ls")
	n := fs.Int("n", 20, "quanti elementi mostrare (0 = tutti)")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	b, _, err := a.backend()
	if err != nil {
		return err
	}
	items, err := b.List()
	if err != nil {
		return err
	}
	if len(items) == 0 {
		fmt.Fprintln(a.Stdout, "nessun elemento")
		return nil
	}
	if *n > 0 && len(items) > *n {
		items = items[:*n]
	}
	tw := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	now := a.Now()
	for _, it := range items {
		title := it.Title
		if it.Updated() {
			title += fmt.Sprintf("  (v%d)", it.Rev())
		}
		if it.OpenNotes > 0 {
			title += fmt.Sprintf("  [%s]", plural(it.OpenNotes, "commento aperto", "commenti aperti"))
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", it.ID, format.Ago(it.Active(), now), dash(it.Project), title)
	}
	return tw.Flush()
}

// --- rm ----------------------------------------------------------------------

func (a *App) rm(args []string) error {
	fs := a.flags("rm")
	ids, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		fmt.Fprintln(a.Stderr, "uso: viewfinder rm ID...")
		return errUsage
	}
	b, _, err := a.backend()
	if err != nil {
		return err
	}
	var failed error
	for _, id := range ids {
		res, err := b.Delete(id)
		if err != nil {
			fmt.Fprintf(a.Stderr, "%s: %v\n", id, err)
			failed = errors.New("alcuni elementi non sono stati eliminati")
			continue
		}
		for _, m := range res.Items {
			fmt.Fprintf(a.Stdout, "eliminato %s  %s\n", m.ID, m.Title)
		}
	}
	return failed
}

// --- prune -------------------------------------------------------------------

func (a *App) prune(args []string) error {
	fs := a.flags("prune")
	days := fs.Int("d", -1, "tieni solo gli elementi degli ultimi N giorni (N×24h)")
	var dry, yes bool
	fs.BoolVar(&dry, "n", false, "mostra cosa cancellerebbe, senza cancellare")
	fs.BoolVar(&dry, "dry-run", false, "come -n")
	fs.BoolVar(&yes, "y", false, "non chiedere conferma")
	fs.BoolVar(&yes, "yes", false, "come -y")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(pos) > 0 {
		return fmt.Errorf("argomenti inattesi: %v (forse -d %s?)", pos, pos[0])
	}

	b, st, err := a.backend()
	if err != nil {
		return err
	}
	if st == nil {
		fmt.Fprintf(a.Stdout, "server spento: lavoro direttamente su %s\n", a.dataDir())
	}

	// The cutoff is fixed now, so an item pushed while we wait for confirmation is kept.
	cutoff := a.Now()
	what := "tutti gli elementi"
	if *days >= 0 {
		cutoff = cutoff.Add(-time.Duration(*days) * 24 * time.Hour)
		what = fmt.Sprintf("gli elementi più vecchi di %d giorni", *days)
	}
	plan, err := b.Prune(cutoff, true)
	if err != nil {
		return err
	}
	if plan.Count == 0 {
		fmt.Fprintln(a.Stdout, "niente da cancellare")
		return nil
	}
	summary := fmt.Sprintf("%s %s, %s", plural(plan.Count, "elemento", "elementi"), "da cancellare", format.Size(plan.Bytes))
	if dry {
		fmt.Fprintf(a.Stdout, "%s (%s):\n", summary, what)
		tw := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
		for _, m := range plan.Items {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", m.ID, format.Clock(m.Active()), format.Size(m.Size), m.Title)
		}
		tw.Flush()
		fmt.Fprintln(a.Stdout, "(prova a vuoto: nessun file toccato)")
		return nil
	}
	if !yes {
		fmt.Fprintf(a.Stdout, "Cancello %s: %s. Confermi? [s/N] ", what, summary)
		line, _ := bufio.NewReader(a.Stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "s", "si", "sì", "y", "yes":
		default:
			fmt.Fprintln(a.Stdout, "annullato")
			return nil
		}
	}
	res, err := b.Prune(cutoff, false)
	if err != nil {
		return err
	}
	fmt.Fprintf(a.Stdout, "cancellati %s, liberati %s\n", plural(res.Count, "elemento", "elementi"), format.Size(res.Bytes))
	return nil
}

// --- status ------------------------------------------------------------------

func (a *App) status(args []string) error {
	fs := a.flags("status")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	_, st, err := a.backend()
	if err != nil {
		return err
	}
	now := a.Now()
	tw := tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', 0)
	row := func(k, format string, v ...any) { fmt.Fprintf(tw, "%s\t"+format+"\n", append([]any{k}, v...)...) }

	var info api.ServerInfo
	var stats store.Stats
	if st != nil {
		info, stats = st.ServerInfo, st.Stats
		row("server", "attivo su %s (pid %d, avviato %s, versione %s)", a.serverURL(), info.PID, format.Ago(info.StartedAt, now), info.Version)
		if info.PublicURL != "" {
			row("pagina", "%s", info.PublicURL)
		}
		row("dati", "%s", info.DataDir)
	} else {
		dir := a.dataDir()
		row("server", "spento (nessuna risposta su %s): letta direttamente la cartella dati", a.serverURL())
		row("dati", "%s", dir)
		l, err := openLocal(dir)
		if err != nil {
			tw.Flush()
			return err
		}
		if stats, err = l.st.Stats(); err != nil {
			tw.Flush()
			return err
		}
	}

	row("elementi", "%d, %s", stats.Count, format.Size(stats.Bytes))
	if stats.Count > 0 {
		row("più recente", "%s  %s  %s", format.Clock(stats.Newest.Active()), stats.Newest.ID, stats.Newest.Title)
		row("più vecchio", "%s  %s  %s", format.Clock(stats.Oldest.Active()), stats.Oldest.ID, stats.Oldest.Title)
	}
	if st != nil {
		row("ritenzione", "%s", format.Duration(info.Keep))
		row("upload max", "%s", format.SizeIEC(info.MaxUpload))
	} else if last, ok := lastServerInfo(a.dataDir()); ok {
		row("ritenzione", "%s (ultima configurazione nota, avvio del %s)", format.Duration(last.Keep), format.Clock(last.StartedAt))
	} else {
		row("ritenzione", "sconosciuta (nessun server avviato su questa cartella)")
	}
	tw.Flush()

	if len(stats.Kinds) > 0 {
		fmt.Fprintln(a.Stdout)
		tw = tabwriter.NewWriter(a.Stdout, 0, 0, 2, ' ', tabwriter.AlignRight)
		for _, k := range stats.Kinds {
			fmt.Fprintf(tw, "  %s\t%d\t%s\t\n", media.Kind(k.Kind).Label(), k.Count, format.Size(k.Bytes))
		}
		tw.Flush()
	}
	return nil
}

// --- version -----------------------------------------------------------------

func (a *App) version(args []string) error {
	fmt.Fprintln(a.Stdout, "viewfinder", a.Version)
	return nil
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
