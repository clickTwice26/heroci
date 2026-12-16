package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"time"

	"github.com/clickTwice26/heroci/docs"
	"github.com/clickTwice26/heroci/internal/errcode"
	"github.com/clickTwice26/heroci/internal/handbook"
)

// book loads the embedded docs with the pages generated from the code.
func (a *App) book(ctx context.Context) (*handbook.Book, error) {
	return handbook.Load(docs.Files, a.ReferencePage(ctx), handbook.ErrorsPage())
}

func runDocs(ctx context.Context, app *App, args []string) error {
	fs := app.newFlags("docs")
	port := fs.Int("port", 7777, "port on 127.0.0.1 to serve the docs on (0: any free port)")
	noOpen := fs.Bool("no-open", false, "do not open a browser")
	print := fs.String("print", "", "print one page as Markdown instead of serving (\"list\" lists the pages)")
	search := fs.String("search", "", "search the docs and print the results instead of serving")
	asJSON := fs.Bool("json", false, "with --search or --print list: print JSON")
	if err := parseFlags(fs, args); err != nil {
		return err
	}
	book, err := app.book(ctx)
	if err != nil {
		return err
	}
	switch {
	case *search != "":
		return printSearch(app, book, *search, *asJSON)
	case *print == "list":
		return printPageList(app, book, *asJSON)
	case *print != "":
		page, ok := book.Page(*print)
		if !ok {
			return errcode.New(errcode.Usage, "no docs page %q; `hero docs --print list` lists them", *print)
		}
		_, err := fmt.Fprint(app.Stdout, page.Markdown)
		return err
	}
	return serveDocs(ctx, app, book, *port, !*noOpen)
}

func printSearch(app *App, book *handbook.Book, query string, asJSON bool) error {
	results := book.Search(query, 10)
	if asJSON {
		if results == nil {
			results = []handbook.Result{}
		}
		return writeJSON(app, results)
	}
	if len(results) == 0 {
		fmt.Fprintln(app.Stdout, "nothing found")
	}
	for _, r := range results {
		where := r.Title
		if r.Heading != "" {
			where += " › " + r.Heading
		}
		fmt.Fprintf(app.Stdout, "%s  (hero docs --print %s)\n    %s\n", where, r.Slug, r.Snippet)
	}
	return nil
}

func printPageList(app *App, book *handbook.Book, asJSON bool) error {
	if asJSON {
		return writeJSON(app, book.Pages())
	}
	for _, p := range book.Pages() {
		fmt.Fprintf(app.Stdout, "%-14s %s\n", p.Slug, p.Title)
	}
	return nil
}

// serveDocs serves the web UI on 127.0.0.1 until ctx is done (Ctrl-C).
func serveDocs(ctx context.Context, app *App, book *handbook.Book, port int, open bool) error {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return errcode.Wrap(errcode.Usage, err, "listen on port %d; pick another with --port", port)
	}
	site := &handbook.Site{Book: book, Version: app.Version, Port: ln.Addr().(*net.TCPAddr).Port}
	server := &http.Server{Handler: site.Handler(), ReadHeaderTimeout: 10 * time.Second}
	url := fmt.Sprintf("http://127.0.0.1:%d/", site.Port)
	fmt.Fprintf(app.Stdout, "heroci docs at %s (for agents: %sllms.txt). Ctrl-C to stop.\n", url, url)
	if open {
		openBrowser(ctx, url)
	}

	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	if err := server.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// openBrowser opens url in the default browser, if there is one. Failing
// is fine: the URL is printed.
func openBrowser(ctx context.Context, url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.CommandContext(ctx, "open", url)
	case "windows":
		cmd = exec.CommandContext(ctx, "rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.CommandContext(ctx, "xdg-open", url)
	}
	if err := cmd.Start(); err == nil {
		go func() { _ = cmd.Wait() }()
	}
}
