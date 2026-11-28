# Paper Fetch

A reference manager where the papers live with the work.

You `cd` into the chapter you are writing, run one command, and the paper lands
*there* — as plain files, next to your notes. No central library to configure,
no database, nothing that stops making sense when the tool goes away.

```bash
cd ~/thesis/ch3
fetchpaper add https://arxiv.org/abs/2006.11239
```

```
~/thesis/ch3/
├── contents.md        every paper here, grouped by tag
└── Ho_2020_Denoising_Diffusion_Probabilistic_Models/
    ├── paper.pdf      the durable, citable artifact
    ├── info.yaml      structured metadata, yours to edit
    ├── fulltext.md    extracted text, reflowed and searchable
    ├── notes.md       your writing
    ├── ref.bib        a real BibTeX entry
    └── provenance.yaml  where all of the above came from
```

Full design rationale: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

## Why

Zotero and Mendeley keep your PDFs in an opaque store with hashed filenames
behind a database. When the tool dies, the library is a puzzle.

Paper Fetch commits to two things:

1. **The data outlasts the tool.** Every decision is tested against one
   question: *if the binary were deleted tomorrow, what would I still have?*
2. **Papers live with the work, not in a library you configure.** The filesystem
   is the organisation. Clone the project on another machine and the papers come
   with it.

A side effect of the first commitment is that the library is as readable to
scripts and AI tools as it is to you: plain files, predictable paths, extracted
text, no API to go through.

## Install

Needs Go 1.25+ to build and `pdftotext` at runtime.

```bash
sudo apt install poppler-utils      # Debian/Ubuntu
sudo dnf install poppler-utils      # Fedora
sudo pacman -S poppler              # Arch

make install                        # builds and installs to ~/.local/bin
make test                           # Go tests
make test-extension                 # extension logic, needs gjs
```

Windows and macOS build from the same source:

```bash
make cross                          # produces dist/ for linux, macos, windows
```

## Use

**One paper, one command.** This is the normal way to use it: stand in the
directory you are writing in, paste the link, done.

```bash
cd ~/thesis/ch3
fetchpaper add https://arxiv.org/abs/2006.11239
fetchpaper add https://journals.sagepub.com/doi/10.1177/0278364913495721
fetchpaper add https://ntrs.nasa.gov/citations/19930093086
fetchpaper add ~/Downloads/some-paper.pdf
```

No inbox, no second step, no picker. When you already know where a paper
belongs — which is most of the time — deferring that decision is work, not
convenience.

If the tool cannot identify a document it stops and asks rather than inventing
a name, because the title becomes the directory name and the citation key, and
nothing re-derives those once they are wrong:

```
! This document could not be identified.
  guess    TECT I AL Mi.'iORAITDUMS
  from     https://ntrs.nasa.gov/api/citations/19930090882/downloads/…
  begins   Autogenous welding is discussed and various methods of testing…

Type the correct title, or: [enter] keep the guess  [s] skip  [o] open the PDF
▸
```

A title you type is itself a lookup key: it is searched against Crossref, and a
confident match fills in the authors, year, DOI and abstract.

**Browsing, rather than working.** The browser extension and the inbox are for
the other mode — when you are reading around a subject and do not yet know
which project anything belongs to. Capture now with `Alt+S`, file later:

```bash
fetchpaper add       # a picker over the inbox and your library together
fetchpaper inbox     # what is waiting
```

The picker covers your inbox *and* your library, because filing a paper you
already own into a new project is the same gesture as filing a new one:

```
╭─ fetchpaper ──────────────────────────────── 2 selected · 3/3 ╮
│ ▸ ▏type to filter                        ~/thesis/chapter-3   │
├───────────────────────────────────────────────────────────────┤
│▌ ✓ Denoising Diffusion Probabilistic Models           library │
│▌    Jonathan Ho, Ajay Jain and Pieter Abbeel · #vision        │
│    Reinforcement learning in robotics: A survey        inbox  │
│     Jens Kober, J. Andrew Bagnell · #robotics                 │
╰─ ↑↓ move · tab select · enter file · esc quit ────────────────╯
```

Type to filter, `↑↓` to move, `tab` to mark several, `enter` to file them all
into the directory you are standing in. `ctrl-a` marks everything shown,
`ctrl-u` clears the filter, `esc` leaves.

It paints no background, so a transparent or blurred terminal stays that way —
the cursor and selections are shown with a bar and a check instead of a
highlight block. When stdin or stdout is redirected it falls back to a plain
numbered list, so scripts still work.

**Read**

```bash
fetchpaper show [terms]                  everything known about one paper
fetchpaper open [terms]                  open the PDF
fetchpaper notes [terms]                 edit your notes in $EDITOR
```

**Organise**

```bash
fetchpaper list [terms] [-tag T] [-l]    list papers
fetchpaper search <terms>                search everything you own
fetchpaper tags                          every tag, by frequency
fetchpaper tag <tag>... [-- dir]         add or remove tags (-tag removes)
fetchpaper status                        what is here, what is pending
```

**Maintain**

```bash
fetchpaper fix [terms]                   re-identify a paper filed badly
fetchpaper contents [dir]                refresh contents.md in a directory
fetchpaper export [terms]                print BibTeX for a whole corpus
fetchpaper reindex                       rebuild the index from disk
fetchpaper doctor                        report papers needing attention
```

`show`, `open` and `notes` resolve a query against the current directory first,
then papers filed in it, then the whole library — so a word from the title is
usually enough, and it finds the copy you are working next to.

Output is themed with [Rosé Pine](https://rosepinetheme.com), degrading from
truecolor to 256 colours to plain text depending on the terminal. `NO_COLOR` and
`FETCHPAPER_COLOR=never` both disable it; piped output is never coloured.

Anything with an identifier works:

```bash
fetchpaper add https://arxiv.org/abs/2006.11239
fetchpaper add 10.1177/0278364913495721
fetchpaper add ~/Downloads/some-paper.pdf
```

A bare PDF is fine — the tool reads the identifier printed inside it and looks
the paper up properly.

## Where things live

| | Path | Holds |
|---|---|---|
| **Inbox** | `~/Downloads/paper-inbox` | captures waiting to be filed |
| **Library** | `~/.local/share/fetchpaper/library` | one pristine copy of everything |
| **Project** | wherever you run the command | your copy, plus your notes |

The library never contains notes. That is what makes it safe for projects to
hold their own copies: nothing you can edit exists in two places, so nothing can
quietly diverge.

Override with `FETCHPAPER_LIBRARY` and `FETCHPAPER_INBOX`.

Starting a new chapter that cites a paper you already have costs a keystroke:
`fetchpaper add` lists the library alongside the inbox, and copying from it
needs no network.

## contents.md

Every directory you file papers into gets a `contents.md`: a table of contents
grouped by tag, carrying each paper's title, authors, abstract and BibTeX entry.
It is written for a reader — open the directory on GitHub, in Obsidian, or in
`less`, and the reading list is right there without running anything.

````markdown
## robotics

<!-- fetchpaper:Kober_2013_Reinforcement_learning_in_robotics_A_survey@robotics -->
### Reinforcement learning in robotics: A survey

**Jens Kober, J. Andrew Bagnell, Jan Peters**

2013 · *The International Journal of Robotics Research* · [doi:10.1177/…](…) · `#control` `#robotics`

Reinforcement learning offers to robotics a framework and set of tools for the
design of sophisticated and hard-to-engineer behaviors. …

<details><summary>BibTeX</summary>

```bibtex
@article{kober2013reinforcement, … }
```

</details>
````

**The file is appended to, never regenerated.** New papers are inserted under
their tag; everything already written — including prose you add yourself, and
sections you invent — is left byte for byte alone. Running it twice on an
unchanged directory produces an identical file.

Each entry is claimed by the HTML comment above it, which is how the tool knows
what it has already written. Delete that comment to have an entry written again;
move the entry anywhere you like and it stays put.

A paper carrying several tags appears in full under one of them — preferring a
tag you chose over one a resolver attached — and as a one-line link under the
rest, so four tags do not mean four copies of an abstract. Papers with no tags
go under `## untagged`.

`fetchpaper add` updates it automatically. To refresh a directory by hand, after
retagging or for papers filed before this existed:

```bash
fetchpaper contents          # this directory
fetchpaper contents ~/thesis/ch3
```

## Browser extension

In [`extension/`](extension/). Load it unpacked from `chrome://extensions`
with developer mode on.

| | Shortcut |
|---|---|
| Save instantly, reusing your last tags | `Alt+Shift+S` |
| Open the popup to change tags | `Alt+S` |

The popup is keyboard-first: the tag field is focused on open, `Enter` saves,
`Esc` closes, and `Alt+1`–`Alt+9` toggle your most-used tags. Your previous tags
are pre-filled, because consecutive captures in a session usually belong
together.

One keystroke saves the PDF *and* a metadata sidecar into the inbox. The sidecar is
the point: a publisher's page carries structured citation markup that does not
exist anywhere inside the PDF, so reading it in the browser produces better
metadata than parsing the document ever will. Being logged in also means
paywalled and bot-blocked downloads simply work.

It asks only for tags, never for a destination — you usually do not know which
project a paper belongs to while you are still reading it. Filing happens later,
with `fetchpaper add` inside the project.

The command line never depends on the extension. Extension APIs change and
review policies shift; the core has to keep working when that happens.

## When something is filed badly

```bash
fetchpaper fix <terms>              re-resolve and rename every copy
fetchpaper fix -n <terms>           show what would change
fetchpaper fix -doi 10.1177/… <terms>
fetchpaper fix -title "The real title" <terms>
```

With no flags it re-resolves from the URL the paper came from, which is what
recovers papers filed before a resolver existed. Failing that it asks.

It renames the library copy *and* every project copy, so nothing is left under
the old name — and because those are your working directories, it lists what it
is about to touch and waits for a yes. `-n` shows the plan and changes nothing.

## Where the metadata comes from

Resolvers are keyed on identifiers and talk to stable APIs, in this order:

1. **arXiv** — metadata, BibTeX, and the only source offering original
   typesetting source
2. **Crossref** — the universal path, via the DOI; works for every major
   publisher. The DOI is read out of the URL wherever a publisher puts it
   there, which SAGE, Springer, Wiley and Taylor & Francis all do
3. **Site identifiers** — a number a site publishes in its own URLs. NASA's
   NTRS is the one that matters here: the whole NACA back catalogue, scanned,
   no DOIs, and OCR text that resolves to nonsense — but the number in the URL
   resolves exactly
4. **The document itself** — an identifier printed inside it re-enters at 1 or 2
5. **Crossref bibliographic search** — a fuzzy title match when nothing is printed
6. **You** — if it gets this far it stops and asks, rather than filing a guess

**OpenAlex** fills what is left, chiefly the abstract, and reports when an open
copy of a paywalled paper exists — which often turns a closed DOI back into an
arXiv preprint with full text available.

BibTeX is **retrieved**, not assembled: `doi.org` and arXiv both serve correct
entries through content negotiation, with the journal, volume, pages and
escaping that a hand-built entry gets wrong.

## Your edits are safe

`info.yaml` is written once, when the paper is first added, and never rewritten.
Machine-managed state lives in `provenance.yaml` instead. Re-filing a paper into
a project you already have it in will not touch your `notes.md`.

`contents.md` is only ever appended to, for the same reason: a file the tool
rewrites is a file you cannot safely annotate.

The index at `~/.local/share/fetchpaper/index.json` is a cache. Delete it and
run `fetchpaper reindex`; nothing is lost, because nothing lives only there.

## Status

Working: the command line, all resolvers, extraction, the library and project
model, `contents.md`, search, export, and the extension.

The extension's pure logic is checked by `make test-extension`; the parts that
need a real browser (`chrome.*`, the DOM) are only exercised by using it.

Not built yet: session mode (`fetchpaper watch`, auto-filing into an armed
project), HTML and LaTeX-source extraction tiers, figure extraction.

Known wrinkles: arXiv's own BibTeX reports the year of the latest version, which
can disagree with the `year` in `info.yaml`.

## License

MIT. See [LICENSE](LICENSE).
