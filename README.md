# Paper Fetch

A reference manager where the papers live with the work.

Metadata and PDFs come from the browser, where you are already signed in. The
papers land as plain files next to your writing. No database, nothing that
stops making sense when the tool goes away.

```bash
fetchpaper serve          # once, in a spare terminal
```

Then hit save in your browser. The paper is identified by Zotero's ~760 site
translators, downloaded with your own session, and filed:

```
~/thesis/ch3/
└── literature_survey/
    ├── contents.md            every paper here, grouped by tag
    └── He_2016_Deep_Residual_Learning_for_Image_Recognition/
        ├── paper.pdf          ┐
        ├── fulltext.md        │ hardlinks to the one copy in your library
        ├── info.yaml          │ — edit or retag anywhere, every project sees it
        ├── ref.bib            ┘
        ├── notes.md           yours, local to this project
        └── provenance.yaml    where all of the above came from
```

Design: [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) ·
[docs/CONNECTOR.md](docs/CONNECTOR.md) · [docs/STORAGE.md](docs/STORAGE.md).

## Why

Zotero and Mendeley keep your PDFs in an opaque store with hashed filenames
behind a database. When the tool dies, the library is a puzzle.

Paper Fetch commits to two things:

1. **The data outlasts the tool.** Every decision is tested against one
   question: *if the binary were deleted tomorrow, what would I still have?*
2. **Papers live with the work.** The filesystem is the organisation. Clone the
   project on another machine and the papers come with it.

What it deliberately does *not* do is identify papers itself. Writing one site
scraper per publisher is a treadmill, and losing that race is what makes a
reference manager file things as `Untitled`. Zotero's community already won it,
so acquisition is theirs and storage is ours.

## Install

Needs Go 1.25+ to build, and `pdftotext` and `pdftoppm` (poppler) at runtime.

```bash
sudo apt install poppler-utils      # Debian/Ubuntu
sudo dnf install poppler-utils      # Fedora
sudo pacman -S poppler              # Arch

make install                        # builds and installs to ~/.local/bin
fetchpaper service install          # wake on capture, sleep otherwise
```

Then install the **Zotero Connector** browser extension. You do *not* need
Zotero itself — the extension talks to whatever answers on `127.0.0.1:23119`,
and fetchpaper answers.

`fetchpaper service install` writes a systemd user socket and service. systemd
holds the port while nothing is running and starts fetchpaper on the first
connection from your browser; fetchpaper exits again after five idle minutes.
Nothing stays resident. `fetchpaper service status` shows whether it is
listening and whether it is awake, and `fetchpaper service uninstall` removes
it. Without systemd, run `fetchpaper serve` in a terminal instead.

**Reading.** If Okular is installed, papers open in it with `--unique`, so
every paper you open lands in the same window. Turn on Okular's *Settings →
Configure Okular → General → Open new files in tabs* (or
`kwriteconfig5 --file okularpartrc --group General --key ShellOpenFileInTabs true`)
and each one becomes a tab, switched with `Ctrl+.` and `Ctrl+,`. Set
`FETCHPAPER_READER` to use another viewer.

## Use

**Capture.** Leave `fetchpaper serve` running and save from the browser. The
extension's popup asks for tags and a note, and lists your project directories
as destinations — so you can file a paper the moment you are looking at it, or
leave it in the library and decide later. The popup's tag field autocompletes
from the tags you already use, and whatever you type or pick there applies
even after the PDF has landed: the save stays open for edits for ten minutes,
as it does in Zotero; removing a tag in the popup removes it again.

**Your tags are yours.** The page itself also supplies terms — IEEE's index
keywords, arXiv's subject classes — which the popup never shows you. Those
are kept as `keywords` in `info.yaml`: searchable, shown dimly in the preview,
but never mixed into your tags, so the tag list and its autocomplete hold only
what you chose. Type each tag and press ⏎ (or a comma); the popup treats
spaces as part of one tag.

```
  fetchpaper  ·  connector
  ────────────────────────────────────────────────────────

  listening   127.0.0.1:23119
  library     ~/.local/share/fetchpaper/library   24 papers
  targets     library  + 3 projects

  save from the browser · ctrl-c to stop

  03:09:16  ▸ Autogenous welding in airplane construction
              Ludwig Kuchel
            · paper.pdf  1.3 MB
            ✓ ~/thesis/ch3  #aerodynamics #welding
```

**Browse.** `fetchpaper` with no arguments opens the browser: three columns —
what contains you, what you are in, and what is under the cursor.

```
 fetchpaper › library                                   gl library 5   gp projects 2   gt tags 6
   library    5 │  Numerical Analysis of Glauert Inflow Formula…  ch3 │    ┌─────────────┐
   projects   2 │  Principles of helicopter aerodynamics…  ★2  ch4 │    │ first page  │
   tags       6 │  What is YOLOv8: An In-Depth Exploration…    ch3 │    │ of the PDF  │
                │  ARE No. L_E10                           ★3  ch4 │    └─────────────┘
                │                                                   │ Numerical Analysis of Glauert
                │                                                   │ Inflow Formula for Single-Rotor…
                │                                                   │  Marjan Dodic et al.
                │                                                   │  2023   journalArticle
                │                                                   │  doi:10.3390/aerospace10030238
                │                                                   │  dodic2023numerical
                │                                                   │  13.5 MB · 31 pages · ~69 min read
                │                                                   │ YOUR NOTES ──────────────────
                │                                                   │ Newton–Raphson converges in 3–4…
  LIBRARY ▸ 5 papers   ● 2 marked                               newest   ? help   1/5
```

**It updates live.** Leave the browser open while you save papers. The
moment you press save, the paper appears at the top of the library with a
moving bar and a seconds counter while your browser downloads the PDF — from
a slow publisher that can take most of a minute. The bar shows activity, not
a percentage, because the extension hands the PDF over only once its download
has finished and never reports progress before that. When the PDF arrives the
bar fills and reads `filing`, and a second later it becomes an ordinary row,
with `arrived · <title>` in the status bar. If you are sitting at the top of the library the cursor follows it, so its
first page and details come up on their own; if you are reading something else
it stays where you are. Retagging or attaching from another terminal shows up
the same way.

Three roots live in the left column — **library**, **projects** and **tags** — so
the others are always a keypress away. Open `projects` and the directory you
are standing in comes first; open a tag and you see every paper carrying it.

**Go into a paper with `l`.** The preview becomes a list of fields — title,
authors, venue, DOI, arXiv, cite key, tags, reading status, abstract, your
notes, BibTeX, the PDF and full-text files, where it is filed. Move between
them with `j`/`k`; `y` copies **just that field**, and `⏎` opens it: the DOI
in your browser, the notes in your editor, the PDF in Okular. `h` comes back
out. So copying only the abstract is `l`, a few `j`, `y`.

**`o` opens the PDF**, in Okular, straight away. `O` opens a menu of everything
else a paper can be opened as: its web page, your notes, the full text, its
record, its folder.

**`y` is a copy menu**, each line previewing exactly what it would copy:

```
  y  cite key          dodic2023numerical
  c  \cite{…}          \cite{dodic2023numerical}
  b  BibTeX            @article{dodic2023numerical, …
  r  reference         Marjan Dodic et al. (2023). Numerical Analysis of …
  t  title · a authors · s abstract · d DOI or link · m Markdown link
  p  PDF path          f  PDF file — paste it into mail or a file manager
```

**Mark several with `space`** (`ctrl-a` marks everything shown) and `y`, `a`,
`r` and the ratings act on all of them: `\cite{a,b,c}` for a whole section,
or every BibTeX entry at once.

**Links are clickable.** DOIs, arXiv ids, the title and the first page itself
are real terminal hyperlinks, and the browser takes the mouse: click a row to
select it, click it again to go in, click a link to open it, scroll with the
wheel. Hold shift to use the terminal's own text selection.

**Reading state and ratings** live in `info.yaml`, as plain fields you can
also edit by hand. `r` cycles *to-read → reading → read*, and `1`–`5` rate
(`0` clears). Opening an unread paper with `o` marks it *reading*. The paper's
icon takes the colour of its state, and ratings show beside it.

**Bookmarks come from Okular.** Okular already remembers the page you were on
when you closed a paper, and reopens there. fetchpaper reads that record, so a
paper you are partway through shows a bookmark and the page in the list, and
*stopped at p. 12 of 31* with a progress bar in the preview. Nothing to set:
read, close, and the bookmark moves. Papers marked read stop showing it.

**Tags in the browser: `t`.** The paper's tags appear as chips. Type, and the
tags you already use are suggested, most used first, with the best match
ghosted after the cursor; `tab` takes it, `⏎` adds what you typed, `⌫` on an
empty line drops the last tag, and `⏎` on an empty line saves. With papers
marked, the tags are added to all of them.

**Citations: `c`.** A column opens on the right listing everything the paper
cites, most cited first, and `tab` switches to the papers that cite it. Each
shows title, authors, year and how often it is cited; ones already in your
library are ticked. `y` copies *Title — Authors* ready to paste into a search,
`Y` the title alone, `⏎` opens its DOI, `s` searches Google Scholar for it.
The lists come from [OpenAlex](https://openalex.org), an open index that has
reference lists even for publishers that hide them elsewhere. They are fetched
once and kept beside the paper as `citations.json`, so the second look is
instant and works offline; `R` refreshes. Only the paper's DOI is sent.
OpenAlex's free tier is a small daily budget shared per network address; if
you ever exhaust it, a free key goes in `FETCHPAPER_OPENALEX_KEY`.

In the library, each paper carries, in small, the projects it is filed in. The
preview also gives its size, page count and reading time, and when a search
matched the full text rather than the title, the passage it matched.

| key | does |
|---|---|
| `j` `k` `↑` `↓` | move · `gg` / `G` top and bottom · `ctrl-d` `ctrl-u` half a page |
| `l` `→` `⏎` | go in — on a paper, into its fields |
| `h` `←` `esc` | go back |
| `gl` `gp` `gt` `tab` | library · projects · tags |
| `/` | search |
| `o` | **open the PDF in Okular** |
| `O` | open… link, notes, full text, record, folder |
| `y` | copy… — or, on a field, copy that field |
| `space` `ctrl-a` | mark · mark everything shown |
| `r` · `1`–`5` `0` | reading status · rating |
| `t` | edit tags, with completion |
| `c` | citations — what it cites, and with `tab` what cites it |
| `a` | attach to this directory's shelf |
| `d` | remove from this project · forget from the library |
| `n` `e` | edit notes · edit `info.yaml` |
| `s` `p` | cycle sort · show or hide the first page |
| `?` `R` `q` | help · reload · quit |

Nothing paints a background except cursor bars, pills and panels, so a
transparent terminal stays transparent.

**Search** is fuzzy over title, authors, journal and tags, and over the full
text, loaded in the background. Title hits outrank body hits. Prefixed terms
filter exactly, and combine:

```
fetchpaper library "inflow a:dodic j:aerospace y:2015-2023 rt:>=3 is:unread has:notes"
```

| prefix | matches |
|---|---|
| `a:` `author:` | an author |
| `j:` `journal:` | a journal or venue |
| `tag:` `t:` | one of your tags |
| `kw:` | a publisher keyword |
| `type:` | an item type, such as `report` or `preprint` |
| `y:2020` `y:>2015` `y:2015-2023` | a year, or a range |
| `rt:4` `rt:>=3` | a rating |
| `is:read` `is:unread` `is:reading` `is:to-read` `is:rated` | reading state |
| `has:notes` `has:abstract` `has:doi` `has:arxiv` | what is present |

The design takes from [bibiman](https://codeberg.org/lukeflo/bibiman) — the
copy and open menus, and a tags list to browse by — and from
[BibTUI](https://github.com/tgoelles/bib_tui): reading state and ratings kept
in the record itself, the prefixed search syntax, and an OSC 52 clipboard
fallback, so copying works over SSH where there is no clipboard tool.

**Attach.** A paper in the library is attached to a project by naming it, or
with `a` in the browser:

```bash
cd ~/thesis/ch3
fetchpaper add glauert
fetchpaper add -tag rotor,inflow glauert     # tag it while you are at it
```

It lands on the project's shelf, `literature_survey/`, as hardlinks — the
original PDF and its Markdown, one copy on disk however many projects cite it —
and `literature_survey/contents.md` gains an entry.

**Remove.** Inside a project, `d` in the browser — or:

```bash
fetchpaper remove glauert        # off this project's shelf; the library keeps it
fetchpaper forget glauert        # out of the library; project copies keep working
```

Both ask first and say exactly what they will touch, including any notes you
would lose. Without a terminal they refuse unless given `-y`.

**Without a browser.** A link, an identifier or a file works from the terminal:

```bash
fetchpaper add https://arxiv.org/abs/2006.11239
fetchpaper add 10.1177/0278364913495721
fetchpaper add ~/Downloads/some-paper.pdf
```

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
fetchpaper status                        what is here, and whether serve is up
```

**Maintain**

```bash
fetchpaper contents [dir]                refresh contents.md in a directory
fetchpaper export [terms]                print BibTeX for a whole corpus
fetchpaper reindex                       rebuild the index from disk
fetchpaper doctor                        report papers needing attention
```

Output is themed with [Rosé Pine](https://rosepinetheme.com), degrading from
truecolor to 256 colours to plain text. It paints no background, so a
transparent terminal stays transparent. `NO_COLOR` and `FETCHPAPER_COLOR=never`
disable it; piped output is never coloured.

## Where things live

| | Path | Holds |
|---|---|---|
| **Library** | `~/.local/share/fetchpaper/library` | one copy of everything you own |
| **Project** | `<project>/literature_survey/` | hardlinks to it, `contents.md`, your notes |

Override the library with `FETCHPAPER_LIBRARY`.

A paper attached to no project is not pending — it is simply unattached.

Projects hold **hardlinks**, not copies and not symlinks. The PDF, the extracted
Markdown, `info.yaml` and `ref.bib` exist once on disk with a name in the library
and a name in each project. `git`, `cp`, `tar` and `rsync` all carry the
content, so a cloned project needs no library; and because the record is shared,
retagging or correcting a paper anywhere is seen everywhere. `notes.md` is the
one file that belongs to the project alone.

Each paper also gets a `thumb.png` of its first page in the library, made once
for the browser's preview, and a `citations.json` the first time you open its
citations. While a PDF is still downloading, `serve` keeps a small marker in
`<library>/.pending/` for the browser's progress row; it is never a paper and
is cleared when the save finishes or fails.

## No document, no save

A capture without its PDF is a failure, reported as one. Nothing is written: no
directory, no metadata, no index entry.

This is deliberate. Metadata without the document is a green tick over an empty
folder, which is worse than an error because you only discover it later. If a
download fails, the browser says so, and the recovery is to save the file by
hand and run `fetchpaper add <the file>`.

## contents.md

Every directory you file papers into gets a `contents.md`: a table of contents
grouped by tag, carrying each paper's title, authors, abstract and BibTeX. Open
the directory on GitHub, in Obsidian, or in `less`, and the reading list is
right there without running anything.

**The file is appended to, never regenerated.** New papers are inserted under
their tag; everything already written — including prose you add yourself, and
sections you invent — is left byte for byte alone. Each entry is claimed by an
HTML comment, which is how the tool knows what it has already written.

```bash
fetchpaper contents          # this directory
fetchpaper contents ~/thesis/ch3
```

## Your edits are safe

`info.yaml` is written once and never rewritten. Machine-managed state lives in
`provenance.yaml` instead. Attaching a paper to a project you already have it in
will not touch your `notes.md`.

The index at `<library>/.index.json` is a cache. Delete it and run
`fetchpaper reindex`; nothing is lost, because nothing lives only there.

## Status

Working: capture through the Zotero Connector, wake-on-demand via systemd,
the browser, project shelves with hardlinks, `contents.md`, search, removal,
export, and the terminal-only acquisition path (arXiv, Crossref, OpenAlex).

Not built: harvesting Okular highlights back into the library. Okular stores
highlights as page geometry rather than text, so recovering what was
highlighted means intersecting those regions with the PDF's word positions —
real work, deliberately left for later.

## License

MIT. See [LICENSE](LICENSE).
