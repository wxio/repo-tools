package artifacts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadPages(t *testing.T) {
	var cases = []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "a comment and a blank line are skipped",
			src:  "# the list\n\ndocs/one.md\n\n# docs/two.md\ndocs/three.md\n",
			want: []string{"docs/one.md", "docs/three.md"},
		},
		{
			name: "the space around a path is taken off",
			src:  "  docs/one.md  \n",
			want: []string{"docs/one.md"},
		},
		{
			name: "an empty file lists nothing",
			src:  "# every line is a comment\n",
			want: nil,
		},
		{
			name: "the last line needs no newline",
			src:  "docs/one.md",
			want: []string{"docs/one.md"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var (
				path = filepath.Join(t.TempDir(), "pages.txt")
				got  []string
				err  error
			)
			if err = os.WriteFile(path, []byte(c.src), 0o644); err != nil {
				t.Fatal(err)
			}
			if got, err = readPages(path); err != nil {
				t.Fatal(err)
			}
			if strings.Join(got, "|") != strings.Join(c.want, "|") {
				t.Fatalf("readPages = %v, want %v", got, c.want)
			}
		})
	}
}

func TestFirstHeading(t *testing.T) {
	var cases = []struct {
		name string
		src  string
		want string
	}{
		{
			name: "the first line is the heading",
			src:  "# The tutorial\n\nA paragraph.\n",
			want: "The tutorial",
		},
		{
			name: "no heading falls back",
			src:  "A paragraph.\n# A later heading\n",
			want: "one.html",
		},
		{
			name: "an empty heading falls back",
			src:  "# \n",
			want: "one.html",
		},
		{
			name: "a heading with no newline after it",
			src:  "# The tutorial",
			want: "The tutorial",
		},
		{
			name: "a level-two heading is not a title",
			src:  "## The tutorial\n",
			want: "one.html",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got = firstHeading([]byte(c.src), "one.html")
			if got != c.want {
				t.Fatalf("firstHeading = %q, want %q", got, c.want)
			}
		})
	}
}

// TestBuild builds two pages and the index, then reads what it wrote. It
// is the whole command short of the flags: the concatenation, the title,
// the rows and the index.
func TestBuild(t *testing.T) {
	var (
		dir  = t.TempDir()
		out  = filepath.Join(dir, "artifacts")
		cmd  = &ArtifactsCmd{}
		got  []byte
		page string
		err  error
	)
	if err = os.WriteFile(filepath.Join(dir, "one.md"),
		[]byte("# The first page\n\nA paragraph.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(dir, "two.md"),
		[]byte("no heading here\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd = &ArtifactsCmd{
		Pages: filepath.Join(dir, "pages.txt"),
		Out:   out,
		Title: "the docs",
	}
	if err = os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err = cmd.build([]string{
		filepath.Join(dir, "one.md"),
		filepath.Join(dir, "two.md"),
	}); err != nil {
		t.Fatal(err)
	}

	// The page holds its Markdown verbatim, and carries the title.
	if got, err = os.ReadFile(filepath.Join(out, "one.html")); err != nil {
		t.Fatal(err)
	}
	page = string(got)
	if !strings.Contains(page, "# The first page\n\nA paragraph.\n") {
		t.Error("one.html does not hold its Markdown verbatim")
	}
	if !strings.Contains(page, "<title>the docs</title>") {
		t.Error("one.html does not carry --title")
	}
	if strings.Contains(page, titleMark) {
		t.Error("one.html still holds the title mark")
	}
	if !strings.HasPrefix(page, "<!DOCTYPE html>") || !strings.HasSuffix(page, "</html>\n") {
		t.Error("one.html is not the head, the page and the tail")
	}

	// The index holds one row per page, and no mark.
	if got, err = os.ReadFile(filepath.Join(out, "index.html")); err != nil {
		t.Fatal(err)
	}
	page = string(got)
	if strings.Contains(page, rowsMark) {
		t.Error("index.html still holds the rows mark")
	}
	if !strings.Contains(page, ">The first page</a>") {
		t.Error("index.html does not name the first page by its heading")
	}
	if !strings.Contains(page, ">two.html</a>") {
		t.Error("index.html does not fall back to the file name")
	}
}

// TestBuildRefusals checks the two refusals: a path that is not in the
// tree, and two pages of one name.
func TestBuildRefusals(t *testing.T) {
	var (
		dir = t.TempDir()
		out = filepath.Join(dir, "artifacts")
		cmd = &ArtifactsCmd{}
		err error
	)
	if err = os.MkdirAll(filepath.Join(dir, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(dir, "b"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"a/one.md", "b/one.md"} {
		if err = os.WriteFile(filepath.Join(dir, p), []byte("# One\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd = &ArtifactsCmd{
		Pages: "pages.txt",
		Out:   out,
		Title: "the docs",
	}
	if err = os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err = cmd.build([]string{filepath.Join(dir, "missing.md")}); err == nil {
		t.Fatal("a page that is not in the tree was accepted")
	} else if !strings.Contains(err.Error(), "not in the tree") {
		t.Fatalf("the message does not name the cause: %v", err)
	}
	if _, err = cmd.build([]string{
		filepath.Join(dir, "a/one.md"),
		filepath.Join(dir, "b/one.md"),
	}); err == nil {
		t.Fatal("two pages of one name were accepted")
	} else if !strings.Contains(err.Error(), "two pages are named one.html") {
		t.Fatalf("the message does not name the cause: %v", err)
	}
}

// TestAssetsHoldTheirMarks reads the three embedded files. A mark that is
// lost in an edit leaves the title or the rows unset, and nothing else
// would report it.
func TestAssetsHoldTheirMarks(t *testing.T) {
	var cases = map[string]string{
		"page.head.html":  titleMark,
		"page.tail.html":  titleMark,
		"index.head.html": rowsMark,
	}
	for name, mark := range cases {
		var (
			b   []byte
			err error
		)
		if b, err = assets.ReadFile("assets/" + name); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), mark) {
			t.Errorf("%s holds no %s", name, mark)
		}
	}
}
