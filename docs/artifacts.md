# artifacts

Builds one stand-alone HTML file per Markdown page, and an index of
them. A reader with no checkout then opens a page from any static
server, from a path or from a USB stick.

```sh
repo-tools artifacts --pages pages.txt --out dist/artifacts
repo-tools artifacts --pages docs/pages.txt --out site/docs --title 'the docs'
```

Run it from the root of the repository the paths in the pages file are
written against. In this repository, where the command is the source,
run it with `go run . artifacts` instead.

| the flag  | what it does                                            |
|-----------|---------------------------------------------------------|
| `--pages` | the file that lists one Markdown path per line          |
| `--out`   | the directory to write; it is emptied first             |
| `--title` | the title a page carries before its own heading is read |

## 1. What a built file is

A concatenation of three parts: a head, the Markdown **verbatim**, and
a tail. The Markdown sits in a `<script type="text/markdown">`, and a
renderer in the tail draws it in the browser.

- **An artifact cannot drift from its source.** It holds the file, not
  a translation of it. Build it again and it is the page once more,
  character for character. There is no second copy of the words to go
  stale.
- **It stands alone.** No font, no script and no stylesheet is fetched.
- **A reader who views the source reads the Markdown.**

The cost: the renderer is a subset of Markdown — headings, fenced
code, tables, lists, block quotes, paragraphs, and inline code, bold
and links. A page that needs more is a page to render another way. A
link to another page of the repository is drawn as plain text, because
the target is not beside the artifact, and a dead link reads worse
than none.

## 2. The three parts are embedded

The head, the tail and the index are `//go:embed` assets of this
command. Every repository that builds artifacts builds them the same
way, and no copy can drift.

The assets name no repository, because this repository is published.
`--title` is how a repository puts its own name on a page.

## 3. The pages file

One path per line, from the root of the repository. A blank line is
skipped, and so is a line that starts with `#`, so the file carries
its own instructions.

```text
# The pages this repository builds, one path per line.

docs/artifacts.md
docs/md-table-fmt.md
```

The built file takes the page's own name, with `.html` in place of
`.md`. So `docs/artifacts.md` is served at `/artifacts.html`.

## 4. The two refusals

| what it refuses                | why                             |
|--------------------------------|---------------------------------|
| a path that is not in the tree | the index would hold a dead row |
| two pages of one name          | the second would write over it  |

Both stop the run and name the path. Neither is repaired: which page
to rename is a decision about words.

## 5. Exit codes

| the code | what it means                                   |
|----------|-------------------------------------------------|
| 0        | every page was built, and the index was written |
| 1        | the command refused; the message says what      |
| 2        | a file could not be read or written             |

`go run` reports a non-zero code as `exit status N` and then exits 1
itself. Run the built binary where the code matters.

## 6. Gotchas

- **`--out` is emptied first.** The command removes the directory and
  makes it again, so a page taken out of the list leaves no file
  behind. Do not point it at a directory that holds anything else.
- **The paths are read from the working directory.** A task that runs
  the command in a subdirectory must give paths from there, or change
  to the root first.
- **The index row's words come from the page's first line.** A page
  whose first line is not a level-one heading is listed by its file
  name.

## 7. Experience

**2026-11-26.** Written to replace a shell task of about 30 lines,
which did the same concatenation with `cat` and the same index with
`sed`. The reason was a second reader: one repository holds a
directory that is published on its own, and that directory could not
call a task above it. The check was that the new command writes the
same bytes as the shell task did, `diff -r` over both outputs, which
it does.
