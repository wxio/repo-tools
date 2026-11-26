// Package subrepoguard is the subrepo-guard subcommand. It keeps a commit on
// one side of a subrepo's boundary, and keeps a forbidden word out of the
// files that side publishes.
//
//	repo-tools subrepo-guard
//	repo-tools subrepo-guard --forbid acme,widget --exclude .prompts
//
// A subrepo is a directory of this repository that is also published as a
// repository of its own. `git subrepo push` and `git subtree push` both carry
// the directory's files AND the subject of every commit that touched them: a
// commit rewritten for the upstream keeps its message and loses the files
// outside the directory. So a commit that stages both sides publishes a
// sentence written about work the upstream cannot show.
//
// The guard runs as a local prek hook, before the commit is made, and refuses
// two things:
//
//   - a commit that stages paths inside a subrepo and paths outside it;
//   - a staged file inside a subrepo that holds one of the --forbid words.
//
// It refuses rather than repairs. Which side to commit first is the author's
// decision, and a word to take out is an edit, not an unstage.
//
// A subrepo is found by its .gitrepo file, the state file `git subrepo`
// writes, so no configuration names a directory. A repository with no
// .gitrepo file passes every commit.
//
// The forbidden words are given on the command line, never written here. A
// repository that must keep a name out of its published directory knows that
// name; this program does not, and it is published itself.
//
// Exit codes:
//
//	0  the commit is on one side, and no staged file holds a word
//	1  the commit is refused; the message says which rule it broke
//	2  the guard itself failed, and the commit is refused with it
package subrepoguard

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path"
	"strings"

	"github.com/wxio/repo-tools/internal/exitcode"
)

const (
	// stateFile marks a subrepo. `git subrepo` writes it, and `git subrepo
	// push` strips it from what it publishes.
	stateFile = ".gitrepo"

	// listLimit caps how many paths each side of the report prints, so a
	// large commit does not bury the explanation under its own file list.
	listLimit = 10

	// exitRefused says the commit is refused.
	exitRefused exitcode.Code = 1

	// exitFailed says the guard could not run.
	exitFailed exitcode.Code = 2
)

// SubrepoGuardCmd is the command line of subrepo-guard.
type SubrepoGuardCmd struct {
	Forbid  []string `opts:"name=forbid" help:"a word no staged file inside a subrepo may hold; repeat the flag, or separate with commas"`
	Exclude []string `opts:"name=exclude" help:"a path prefix both rules skip, such as .prompts; repeat the flag, or separate with commas"`
}

// NewSubrepoGuardCmd returns the command line of subrepo-guard. Both lists are
// empty by default: with no --forbid the guard checks the boundary alone.
func NewSubrepoGuardCmd() *SubrepoGuardCmd {
	return &SubrepoGuardCmd{}
}

func (g *SubrepoGuardCmd) Run() error {
	var (
		subrepos []string
		paths    []string
		forbid   = splitList(g.Forbid)
		exclude  = splitList(g.Exclude)
		report   string
		err      error
	)
	if subrepos, err = subrepoDirs(); err != nil {
		return guardFailed(err)
	}
	if len(subrepos) == 0 {
		return nil
	}
	if paths, err = stagedPaths(); err != nil {
		return guardFailed(err)
	}
	paths = keep(paths, exclude)

	if report = checkBoundary(subrepos, paths); report != "" {
		fmt.Fprint(os.Stderr, report)
		return exitRefused
	}
	if report, err = checkWords(subrepos, paths, forbid); err != nil {
		return guardFailed(err)
	}
	if report != "" {
		fmt.Fprint(os.Stderr, report)
		return exitRefused
	}
	return nil
}

// guardFailed reports a failure of the guard itself, rather than of the
// commit.
func guardFailed(err error) error {
	fmt.Fprintf(os.Stderr, "subrepo-guard: %v\n", err)
	return exitFailed
}

// checkBoundary returns the message to show when the staged paths fall on both
// sides of one subrepo, and "" when they do not.
//
// Each subrepo is weighed on its own. A commit that stages two subrepos and
// nothing else is refused twice over, which is right: each of them publishes
// the subject, and neither can show the other's files.
func checkBoundary(subrepos, paths []string) string {
	var (
		inside  []string
		outside []string
		b       strings.Builder
	)
	for _, dir := range subrepos {
		if inside, outside = partition(dir, paths); len(inside) == 0 || len(outside) == 0 {
			continue
		}
		fmt.Fprintf(&b, "The files under %s/ have to be committed on their own.\n\n", dir)
		fmt.Fprintf(&b, "  %s/ is published as a repository of its own, and a push carries\n", dir)
		b.WriteString("  the subject of each commit that touched it. A commit of both sides\n")
		b.WriteString("  publishes a sentence about files the other repository never sees.\n\n")
		writeList(&b, fmt.Sprintf("file(s) under %s/", dir), inside)
		writeList(&b, "file(s) outside it", outside)
		b.WriteString("\nStage one side at a time, for example:\n\n")
		fmt.Fprintf(&b, "    git restore --staged %s\n", dir)
		return b.String()
	}
	return ""
}

// checkWords returns the message to show when a staged file inside a subrepo
// holds one of the forbidden words, and "" when none does.
//
// It reads each file from the index, not from the working tree, because the
// index is what the commit holds. The match is case-insensitive: a name is as
// published in any case.
func checkWords(subrepos, paths, forbid []string) (string, error) {
	var (
		hits []hit
		b    strings.Builder
		err  error
	)
	if len(forbid) == 0 {
		return "", nil
	}
	for _, p := range paths {
		var (
			dir  string
			blob []byte
		)
		if dir = subrepoOf(subrepos, p); dir == "" {
			continue
		}
		if blob, err = stagedBlob(p); err != nil {
			return "", err
		}
		hits = append(hits, scan(p, blob, forbid)...)
	}
	if len(hits) == 0 {
		return "", nil
	}

	fmt.Fprintf(&b, "%d staged line(s) inside a subrepo hold a forbidden word.\n\n", len(hits))
	b.WriteString("  A subrepo is published, and the word is one this repository keeps\n")
	b.WriteString("  out of what it publishes. Edit the line, stage it again, and commit.\n\n")
	for _, h := range hits[:min(len(hits), listLimit)] {
		fmt.Fprintf(&b, "    %s:%d: %s\n", h.path, h.line, h.word)
		fmt.Fprintf(&b, "      %s\n", h.text)
	}
	if len(hits) > listLimit {
		fmt.Fprintf(&b, "    ... and %d more\n", len(hits)-listLimit)
	}
	return b.String(), nil
}

// hit is one line of one staged file that holds one forbidden word.
type hit struct {
	path string
	line int
	word string
	text string
}

// scan returns a hit for each line of blob that holds a forbidden word. A line
// that holds two words is reported once per word, because taking one out does
// not take the other out.
//
// A blob with a NUL byte in its first bytes is binary, and is skipped: a match
// in it is not a line anyone can read or edit.
func scan(p string, blob []byte, forbid []string) []hit {
	var hits []hit
	if bytes.IndexByte(blob[:min(len(blob), 8000)], 0) >= 0 {
		return nil
	}
	for i, line := range strings.Split(string(blob), "\n") {
		var lower = strings.ToLower(line)
		for _, w := range forbid {
			if !holdsWord(lower, strings.ToLower(w)) {
				continue
			}
			hits = append(hits, hit{
				path: p,
				line: i + 1,
				word: w,
				text: trim(line),
			})
		}
	}
	return hits
}

// holdsWord reports whether line holds word as a whole word. Both are lower
// case already.
//
// This is `grep -w`, and it is the difference between a check that can be
// obeyed and one that cannot. A forbidden word is a project's name, and a
// name is a word: `acme` is one in `the acme page`, in `"acme/go"` and in
// `acme-widget`, and is not one in `valueFromState` or in `placement`. An
// identifier that merely spells a name inside a longer word belongs to
// whoever wrote the interface, and no repository can rename it to pass a
// commit hook.
func holdsWord(line, word string) bool {
	var at int
	for {
		var i = strings.Index(line[at:], word)
		if i < 0 {
			return false
		}
		i += at
		if !wordRune(before(line, i)) && !wordRune(after(line, i+len(word))) {
			return true
		}
		at = i + 1
	}
}

// before returns the byte before i, and 0 at the start of the line.
func before(line string, i int) byte {
	if i == 0 {
		return 0
	}
	return line[i-1]
}

// after returns the byte at i, and 0 at the end of the line.
func after(line string, i int) byte {
	if i >= len(line) {
		return 0
	}
	return line[i]
}

// wordRune reports whether b continues a word: a letter, a digit or an
// underscore, as `grep -w` has it. A hyphen and a slash do not, so
// `acme-widget` and `"acme/go"` both hold the word `acme`.
func wordRune(b byte) bool {
	return b == '_' ||
		(b >= '0' && b <= '9') ||
		(b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z') ||
		b >= 0x80
}

// trim shortens a line to what fits one report row, and takes the leading
// space off so the report's own indent is the only one.
func trim(line string) string {
	var runes = []rune(strings.TrimSpace(line))
	if len(runes) <= 72 {
		return string(runes)
	}
	return string(runes[:72]) + "..."
}

// partition splits the staged paths into those under dir and those outside it.
//
// The subrepo's own .gitrepo file counts as inside. `git subrepo push` writes
// it, so a commit that holds it alone is the push's own record, and the push
// strips it from what it publishes.
func partition(dir string, paths []string) (inside, outside []string) {
	for _, p := range paths {
		if under(dir, p) {
			inside = append(inside, p)
			continue
		}
		outside = append(outside, p)
	}
	return inside, outside
}

// subrepoOf returns the subrepo directory that holds p, and "" when no subrepo
// does. The longest match wins, so a subrepo inside a subrepo answers for its
// own files.
func subrepoOf(subrepos []string, p string) string {
	var found string
	for _, dir := range subrepos {
		if under(dir, p) && len(dir) > len(found) {
			found = dir
		}
	}
	return found
}

// under reports whether the path p is dir itself or a file below it.
func under(dir, p string) bool {
	return p == dir || strings.HasPrefix(p, dir+"/")
}

// keep drops every path that one of the exclude prefixes holds. A prefix is a
// directory or a file, with no trailing slash: `.prompts` holds
// `.prompts/output/a.md`.
func keep(paths, exclude []string) []string {
	var kept []string
	for _, p := range paths {
		var skip bool
		for _, e := range exclude {
			if under(strings.TrimSuffix(e, "/"), p) {
				skip = true
				break
			}
		}
		if !skip {
			kept = append(kept, p)
		}
	}
	return kept
}

// splitList flattens the repeats of a flag and the commas inside each, so
// `--forbid a,b --forbid c` and `--forbid a --forbid b --forbid c` are one
// list. An empty entry is dropped: `--forbid with an empty value` then turns nothing off by
// matching everything.
func splitList(values []string) []string {
	var out []string
	for _, v := range values {
		for _, w := range strings.Split(v, ",") {
			if w = strings.TrimSpace(w); w != "" {
				out = append(out, w)
			}
		}
	}
	return out
}

// subrepoDirs lists the directory of each .gitrepo file this repository
// tracks, without its trailing slash. A .gitrepo at the root would mean the
// whole repository is a subrepo of another, which no boundary can hold, so it
// is not listed.
func subrepoDirs() ([]string, error) {
	var (
		out  []byte
		dirs []string
		err  error
	)
	if out, err = git("ls-files", "-z", "--", "*/"+stateFile, stateFile); err != nil {
		return nil, err
	}
	for _, p := range splitNUL(out) {
		var dir = path.Dir(p)
		if dir == "." {
			continue
		}
		dirs = append(dirs, dir)
	}
	return dirs, nil
}

// stagedPaths lists what the commit about to be made will contain.
//
// It asks git rather than reading the file list prek hands the hook: prek
// splits a long list over several invocations, and a batch that happened to
// hold one side alone would look clean on its own. --no-renames keeps every
// entry a single path, so the -z stream needs no further parsing.
//
// --diff-filter=d drops a deletion: a file the commit removes has no content
// in the index to read, and removing a file from a subrepo is not a leak.
func stagedPaths() ([]string, error) {
	var (
		out []byte
		err error
	)
	if out, err = git("diff", "--cached", "--name-only", "--no-renames",
		"--diff-filter=d", "-z"); err != nil {
		return nil, err
	}
	return splitNUL(out), nil
}

// stagedBlob returns the content of p as the commit will hold it.
func stagedBlob(p string) ([]byte, error) {
	return git("show", ":"+p)
}

// git runs one git command and returns its standard output.
func git(args ...string) ([]byte, error) {
	var (
		cmd    = exec.Command("git", args...)
		stderr bytes.Buffer
		out    []byte
		err    error
	)
	cmd.Stderr = &stderr
	if out, err = cmd.Output(); err != nil {
		return nil, fmt.Errorf("git %s: %w: %s",
			strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// splitNUL splits git's -z output, which terminates — rather than separates —
// each path with a NUL.
func splitNUL(out []byte) []string {
	var paths []string
	for _, p := range bytes.Split(out, []byte{0}) {
		if len(p) == 0 {
			continue
		}
		paths = append(paths, string(p))
	}
	return paths
}

// writeList renders one side of the report, truncated to listLimit paths.
func writeList(b *strings.Builder, label string, paths []string) {
	fmt.Fprintf(b, "  %d staged %s:\n", len(paths), label)
	for _, p := range paths[:min(len(paths), listLimit)] {
		fmt.Fprintf(b, "    %s\n", p)
	}
	if len(paths) > listLimit {
		fmt.Fprintf(b, "    ... and %d more\n", len(paths)-listLimit)
	}
}
