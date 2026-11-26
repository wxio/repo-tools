// Package artifacts is the artifacts subcommand. It builds one
// stand-alone HTML file per Markdown page, and an index of them.
//
//	repo-tools artifacts --pages pages.txt --out dist/artifacts
//	repo-tools artifacts --pages pages.txt --out dist/artifacts --title 'the docs'
//
// A built file is a concatenation of three parts: a head, the Markdown
// page verbatim, and a tail. The Markdown sits in a script element, and a
// renderer in the tail draws it in the browser. Two things follow. An
// artifact cannot drift from its source, because it holds the file and
// not a translation of it. And it stands alone: it fetches no font, no
// script and no stylesheet, so it opens from a server, from a path or
// from a USB stick, and it prints.
//
// The three HTML parts are embedded in this program, so every repository
// that builds artifacts builds them the same way, and no copy can drift.
//
// The pages file lists one path per line. A blank line is skipped, and
// so is a line that starts with #. Each path is read from the working
// directory, so run the command from the root of the repository the
// paths are written against.
//
// Exit codes:
//
//	0  every page was built, and the index was written
//	1  the command refused; the message says what it found
//	2  a file could not be read or written
package artifacts

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/wxio/repo-tools/internal/exitcode"
)

// assets holds the three parts of a built page. They are embedded so that
// the renderer travels with the command.
//
//go:embed assets/page.head.html assets/page.tail.html assets/index.head.html
var assets embed.FS

const (
	// titleMark is where the fallback title goes in the two page parts.
	// The page's own first heading wins at run time; this is what a
	// reader sees before the renderer runs, and when the page has no
	// heading.
	titleMark = "{{TITLE}}"

	// rowsMark is where the index's rows go in the index part.
	rowsMark = "<!--rows-->"

	// exitRefused says the command refused what it was given.
	exitRefused exitcode.Code = 1

	// exitFailed says a file could not be read or written.
	exitFailed exitcode.Code = 2
)

// ArtifactsCmd is the command line of artifacts.
type ArtifactsCmd struct {
	Pages string `opts:"name=pages" help:"the file that lists one Markdown path per line"`
	Out   string `opts:"name=out" help:"the directory to write; it is emptied first"`
	Title string `opts:"name=title" help:"the title a built page carries before its own heading is read"`
}

// NewArtifactsCmd returns the command line of artifacts, with the default
// of its title set. The default names no repository, because this program
// is published and every repository that runs it names itself.
func NewArtifactsCmd() *ArtifactsCmd {
	return &ArtifactsCmd{
		Title: "Documentation",
	}
}

func (c *ArtifactsCmd) Run() error {
	var (
		list  []string
		index string
		err   error
	)
	if c.Pages == "" {
		fmt.Fprintln(os.Stderr, "artifacts: no --pages file given; see --help")
		return exitRefused
	}
	if c.Out == "" {
		fmt.Fprintln(os.Stderr, "artifacts: no --out directory given; see --help")
		return exitRefused
	}
	if list, err = readPages(c.Pages); err != nil {
		fmt.Fprintf(os.Stderr, "artifacts: %v\n", err)
		return exitFailed
	}
	if err = os.RemoveAll(c.Out); err != nil {
		fmt.Fprintf(os.Stderr, "artifacts: %v\n", err)
		return exitFailed
	}
	if err = os.MkdirAll(c.Out, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "artifacts: %v\n", err)
		return exitFailed
	}
	if index, err = c.build(list); err != nil {
		fmt.Fprintf(os.Stderr, "artifacts: %v\n", err)
		return exitRefused
	}
	fmt.Printf("artifacts: the index -> %s\n", index)
	return nil
}

// build writes one file per page, then the index. It returns the path of
// the index.
//
// A page that is not in the tree, and a second page of one name, are both
// refusals rather than silent losses: the first would publish a listing
// with a dead row, and the second would write over the first.
func (c *ArtifactsCmd) build(list []string) (string, error) {
	var (
		head  []byte
		tail  []byte
		rows  strings.Builder
		index string
		err   error
	)
	if head, err = asset("page.head.html", c.Title); err != nil {
		return "", err
	}
	if tail, err = asset("page.tail.html", c.Title); err != nil {
		return "", err
	}
	for _, page := range list {
		var (
			src  []byte
			name = strings.TrimSuffix(filepath.Base(page), ".md") + ".html"
			out  = filepath.Join(c.Out, name)
		)
		if src, err = os.ReadFile(page); err != nil {
			return "", fmt.Errorf("%s names %s, which is not in the tree", c.Pages, page)
		}
		if _, err = os.Stat(out); err == nil {
			return "", fmt.Errorf("two pages are named %s; rename one", name)
		}
		if err = os.WriteFile(out, join(head, src, tail), 0o644); err != nil {
			return "", err
		}
		fmt.Fprintf(&rows, "<li><a href=\"%s\">%s</a><span>%s</span></li>",
			name, firstHeading(src, name), page)
		fmt.Printf("artifacts: %s -> %s\n", page, out)
	}

	var body []byte
	if body, err = asset("index.head.html", c.Title); err != nil {
		return "", err
	}
	index = filepath.Join(c.Out, "index.html")
	if err = os.WriteFile(index,
		[]byte(strings.Replace(string(body), rowsMark, rows.String(), 1)),
		0o644); err != nil {
		return "", err
	}
	return index, nil
}

// asset reads one embedded part and puts the title in it.
func asset(name, title string) ([]byte, error) {
	var (
		b   []byte
		err error
	)
	if b, err = assets.ReadFile("assets/" + name); err != nil {
		return nil, err
	}
	return []byte(strings.ReplaceAll(string(b), titleMark, title)), nil
}

// join concatenates the three parts of a built page. It adds nothing
// between them, so the Markdown is in the file character for character.
func join(head, src, tail []byte) []byte {
	var out = make([]byte, 0, len(head)+len(src)+len(tail))
	out = append(out, head...)
	out = append(out, src...)
	out = append(out, tail...)
	return out
}

// firstHeading returns the page's title for the index row: the first line,
// with its "# " taken off. It returns fallback when the first line is not
// a level-one heading, because a row with no words is a row no one can
// click with intent.
func firstHeading(src []byte, fallback string) string {
	var (
		text  = string(src)
		first string
	)
	if i := strings.IndexByte(text, '\n'); i >= 0 {
		first = text[:i]
	} else {
		first = text
	}
	if !strings.HasPrefix(first, "# ") {
		return fallback
	}
	if first = strings.TrimPrefix(first, "# "); first == "" {
		return fallback
	}
	return first
}

// readPages reads the pages file. It drops a blank line and a comment
// line, and takes the space off each path, which is what a list a person
// maintains needs.
func readPages(path string) ([]string, error) {
	var (
		b    []byte
		list []string
		err  error
	)
	if b, err = os.ReadFile(path); err != nil {
		return nil, err
	}
	for _, line := range strings.Split(string(b), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		list = append(list, line)
	}
	return list, nil
}
