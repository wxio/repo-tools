package subrepoguard

import (
	"strings"
	"testing"
)

func TestCheckBoundary(t *testing.T) {
	var cases = []struct {
		name     string
		subrepos []string
		paths    []string
		refused  bool
	}{
		{
			name:     "nothing staged",
			subrepos: []string{"uireg"},
			paths:    nil,
			refused:  false,
		},
		{
			name:     "the subrepo alone",
			subrepos: []string{"uireg"},
			paths:    []string{"uireg/go/server/server.go", "uireg/README.md"},
			refused:  false,
		},
		{
			name:     "outside alone",
			subrepos: []string{"uireg"},
			paths:    []string{"AGENTS.md", "web/AGENTS.md"},
			refused:  false,
		},
		{
			name:     "both sides",
			subrepos: []string{"uireg"},
			paths:    []string{"uireg/README.md", "AGENTS.md"},
			refused:  true,
		},
		{
			name:     "the state file is inside",
			subrepos: []string{"uireg"},
			paths:    []string{"uireg/.gitrepo"},
			refused:  false,
		},
		{
			name:     "the state file with a file outside",
			subrepos: []string{"uireg"},
			paths:    []string{"uireg/.gitrepo", "Taskfile.yml"},
			refused:  true,
		},
		{
			name:     "a path that merely starts with the name",
			subrepos: []string{"uireg"},
			paths:    []string{"uireg-docs/a.md", "uiregrc"},
			refused:  false,
		},
		{
			name:     "two subrepos in one commit",
			subrepos: []string{"uireg", "other"},
			paths:    []string{"uireg/a.go", "other/b.go"},
			refused:  true,
		},
		{
			name:     "no subrepo in the commit at all",
			subrepos: []string{"uireg"},
			paths:    []string{"a.go", "b.go"},
			refused:  false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var report = checkBoundary(c.subrepos, c.paths)
			if (report != "") != c.refused {
				t.Fatalf("refused = %v, want %v; report:\n%s",
					report != "", c.refused, report)
			}
		})
	}
}

func TestCheckBoundaryReport(t *testing.T) {
	var report = checkBoundary(
		[]string{"uireg"},
		[]string{"uireg/README.md", "AGENTS.md"},
	)
	for _, want := range []string{
		"uireg/",
		"uireg/README.md",
		"AGENTS.md",
		"git restore --staged uireg",
	} {
		if !strings.Contains(report, want) {
			t.Errorf("the report does not name %q:\n%s", want, report)
		}
	}
}

func TestScan(t *testing.T) {
	var cases = []struct {
		name   string
		blob   string
		forbid []string
		want   int
	}{
		{
			name:   "no word",
			blob:   "package main\n\nfunc main() {}\n",
			forbid: []string{"acme"},
			want:   0,
		},
		{
			name:   "one word on one line",
			blob:   "// the acme page\nfunc main() {}\n",
			forbid: []string{"acme"},
			want:   1,
		},
		{
			name:   "the match is case-insensitive",
			blob:   "import \"Acme/widget\"\n",
			forbid: []string{"acme"},
			want:   1,
		},
		{
			name:   "a word inside a longer word does not match",
			blob:   "const valueFromAcme = 1\n",
			forbid: []string{"acme"},
			want:   0,
		},
		{
			name:   "a hyphen ends a word",
			blob:   "import \"acme-widget\"\n",
			forbid: []string{"acme"},
			want:   1,
		},
		{
			name:   "a slash ends a word",
			blob:   "import \"acme/go\"\n",
			forbid: []string{"acme"},
			want:   1,
		},
		{
			name:   "a digit continues a word",
			blob:   "const acme2 = 1\n",
			forbid: []string{"acme"},
			want:   0,
		},
		{
			name:   "an underscore continues a word",
			blob:   "const my_acme_key = 1\n",
			forbid: []string{"acme"},
			want:   0,
		},
		{
			name:   "the second occurrence is the whole word",
			blob:   "valueFromAcme and acme\n",
			forbid: []string{"acme"},
			want:   1,
		},
		{
			name:   "two words on one line are two hits",
			blob:   "// acme and widget\n",
			forbid: []string{"acme", "widget"},
			want:   2,
		},
		{
			name:   "one word on two lines is two hits",
			blob:   "// acme\n// acme again\n",
			forbid: []string{"acme"},
			want:   2,
		},
		{
			name:   "a binary blob is skipped",
			blob:   "acme\x00\x01\x02",
			forbid: []string{"acme"},
			want:   0,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var hits = scan("a.go", []byte(c.blob), c.forbid)
			if len(hits) != c.want {
				t.Fatalf("got %d hit(s), want %d: %v", len(hits), c.want, hits)
			}
		})
	}
}

func TestScanReportsTheLine(t *testing.T) {
	var hits = scan("uireg/README.md", []byte("one\ntwo acme two\nthree\n"), []string{"acme"})
	if len(hits) != 1 {
		t.Fatalf("got %d hit(s), want 1", len(hits))
	}
	if hits[0].line != 2 {
		t.Errorf("line = %d, want 2", hits[0].line)
	}
	if hits[0].text != "two acme two" {
		t.Errorf("text = %q, want %q", hits[0].text, "two acme two")
	}
	if hits[0].path != "uireg/README.md" {
		t.Errorf("path = %q", hits[0].path)
	}
}

func TestKeep(t *testing.T) {
	var (
		paths = []string{
			".prompts/output/a.md",
			".prompts/history/main/001.md",
			"uireg/README.md",
			".promptsrc",
		}
		kept = keep(paths, []string{".prompts"})
		want = []string{"uireg/README.md", ".promptsrc"}
	)
	if strings.Join(kept, " ") != strings.Join(want, " ") {
		t.Fatalf("kept %v, want %v", kept, want)
	}
}

func TestSplitList(t *testing.T) {
	var cases = []struct {
		name   string
		values []string
		want   string
	}{
		{name: "none", values: nil, want: ""},
		{name: "one", values: []string{"acme"}, want: "acme"},
		{name: "commas", values: []string{"acme,widget"}, want: "acme widget"},
		{name: "repeats", values: []string{"acme", "widget"}, want: "acme widget"},
		{name: "both", values: []string{"a,b", "c"}, want: "a b c"},
		{name: "spaces and empties", values: []string{" a , ,b "}, want: "a b"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got = strings.Join(splitList(c.values), " ")
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestSubrepoOf(t *testing.T) {
	var subrepos = []string{"uireg", "uireg/inner"}
	for _, c := range []struct {
		path string
		want string
	}{
		{path: "uireg/a.go", want: "uireg"},
		{path: "uireg/inner/a.go", want: "uireg/inner"},
		{path: "web/a.ts", want: ""},
		{path: "uiregrc", want: ""},
	} {
		if got := subrepoOf(subrepos, c.path); got != c.want {
			t.Errorf("subrepoOf(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}
