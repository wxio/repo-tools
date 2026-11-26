# subrepo-guard

```sh
repo-tools subrepo-guard
repo-tools subrepo-guard --forbid acme,widget --exclude .prompts
```

It runs before a commit, as a local prek hook, and refuses two things:

- a commit that stages files **inside** a subrepo and files **outside**
  it;
- a staged file inside a subrepo that holds one of the `--forbid`
  words.

It changes nothing. A commit it refuses is one a person decides about.

## What a subrepo is here

A directory of this repository that is also published as a repository
of its own, by
[git-subrepo](https://github.com/ingydotnet/git-subrepo) or by
`git subtree push`. The guard finds each one by its `.gitrepo` file, so
no configuration names a directory, and a repository with no `.gitrepo`
file passes every commit.

## Why the boundary matters

**A push carries the files and the commit subjects.** `git subrepo
push` and `git subtree push` both rewrite each commit that touched the
directory into an upstream commit. The rewritten commit keeps its
author, its date and its **message**, and loses the files outside the
directory.

So a commit of both sides publishes a sentence written about work the
upstream repository never sees. The sentence is the leak, not the
files. Nothing warns, and a published commit cannot be unpublished.

## The flags

| the flag    | what it does                                    |
|-------------|-------------------------------------------------|
| `--forbid`  | a word no staged file inside a subrepo may hold |
| `--exclude` | a path prefix both rules skip                   |

Both take a comma-separated list, and both may be repeated:
`--forbid a,b` and `--forbid a --forbid b` are one list.

**The forbidden words are given, never held here.** A repository that
keeps a name out of what it publishes knows that name. This program is
published itself, so it holds none.

`--exclude .prompts` is the usual one: the prompt records are policed
by `prompt-history-guard`, which keeps them in commits of their own, so
the boundary rule must not see them.

## The match

`--forbid` matches a whole word, as `grep -w` does, and the case does
not matter. `acme` finds `Acme`, `acme-widget` and `"acme/go"`, and
does not find `valueFromAcme` or `acme2`. A letter, a digit and an
underscore continue a word; a hyphen, a slash and a dot end one. A
line that holds two words is reported once for each, because taking
one out does not take the other out.

**A whole word is the only rule a repository can obey.** A forbidden
word is a project's name, and a name is a word. An identifier that
spells one inside a longer word belongs to whoever wrote the
interface, and no repository can rename it to get a commit through.

The guard reads each staged file **from the index**, which is what the
commit holds, not from the working tree. A deletion is skipped: a file
the commit removes has no content, and removing a file from a subrepo
is not a leak. A file whose first bytes hold a NUL is binary, and is
skipped: a match in it is not a line anyone can edit.

## The hook

```toml
{
  id = "subrepo-guard",
  name = "a commit stays on one side of a subrepo",
  entry = "repo-tools subrepo-guard --forbid acme,widget --exclude .prompts",
  language = "system",
  pass_filenames = false,
  always_run = true
}
```

`pass_filenames = false` and `always_run = true` are both needed. prek
splits a long file list over several invocations, and a batch that
happened to hold one side alone would look clean on its own, so the
guard asks git for the whole staged list itself.

## Exit codes

| the code | what it means                                      |
|----------|----------------------------------------------------|
| 0        | the commit is on one side, and holds no word       |
| 1        | the commit is refused; the message says which rule |
| 2        | the guard itself failed, and the commit stops      |

## What to do when it refuses

**The boundary.** Stage one side, commit, then stage the other:

```sh
git restore --staged uireg
git commit -m '...'          # the outside
git add uireg && git commit  # the subrepo
```

**A word.** Edit the line the message names. The message prints the
file, the line number, the word and the line itself, for the first ten
hits.

## Experience

**2026-11-26.** Written for a repository that holds one public project
inside a private one, and pushes it out with `git subrepo push` at
stable points. The boundary rule was the reason the command exists; the
`--forbid` rule was added in the same hour, because the sweep it polices
had 106 hits in 34 files on the day the directory was marked.
