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
├── contents.md        every paper here, grouped by tag
└── Ho_2020_Denoising_Diffusion_Probabilistic_Models/
    ├── paper.pdf      hardlink to the one copy in your inbox
    ├── fulltext.md    extracted text, reflowed and searchable
    ├── info.yaml      structured metadata, yours to edit
    ├── notes.md       your writing
    ├── ref.bib        a real BibTeX entry
    └── provenance.yaml  where all of the above came from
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

Needs Go 1.25+ to build and `pdftotext` at runtime.

```bash
sudo apt install poppler-utils      # Debian/Ubuntu
sudo dnf install poppler-utils      # Fedora
sudo pacman -S poppler              # Arch

make install                        # builds and installs to ~/.local/bin
make test
```

Then install the **Zotero Connector** browser extension. You do *not* need
Zotero itself — the extension talks to whatever answers on `127.0.0.1:23119`,
and `fetchpaper serve` answers.

## Use

**Capture.** Leave `fetchpaper serve` running and save from the browser. The
extension's popup asks for tags and a note, and lists your project directories
as destinations — so you can file a paper the moment you are looking at it, or
leave it in the inbox and decide later.

```
  fetchpaper  ·  connector
  ────────────────────────────────────────────────────────

  listening   127.0.0.1:23119
  inbox       ~/.local/share/fetchpaper/inbox   24 papers
  targets     inbox  + 3 projects

  save from the browser · ctrl-c to stop

  03:09:16  ▸ Autogenous welding in airplane construction
              Ludwig Kuchel
            · paper.pdf  1.3 MB
            ✓ ~/thesis/ch3  #aerodynamics #welding
```

**Browse.** `fetchpaper` with no arguments opens the browser: three columns —
what contains you, what you are in, and what is under the cursor.

```
╭───────────────────┬─ fetchpaper › inbox › Deep Residual Learning ───────────┬──────────────────────────╮
│   inbox           │  ▪ Deep Residual Learning for Image Recognition     ch3 │ Deep Residual Learning   │
│   projects        │  ▪ Denoising Diffusion Probabilistic Models         ch3 │ for Image Recognition    │
│                   │  ▪ Reinforcement learning in robotics: A survey         │                          │
│                   │  ▪ Autogenous welding in airplane construction      ch4 │ Kaiming He, Xiangyu…     │
│                   │                                                        │ 2016  ·  preprint        │
│                   │                                                        │ arXiv:1512.03385         │
│                   │                                                        │ #vision                  │
│                   │                                                        │                          │
│                   │                                                        │ Deeper neural networks   │
│                   │                                                        │ are more difficult to…   │
│                   │                                                        │                          │
│                   │                                                        │ in ch3                   │
╰───────────────────┴─ INBOX  jk · l open · h back · / find · a attach · y bib ──────────────────── 1/24 ╯
```

Two things live at the top: **inbox** and **projects**. Open `projects` and the
directory you are standing in comes first, marked in rose; open one of those
and you see its shelf.

In the inbox column each paper carries, in small, the projects it is filed in —
so you can see what is cited where without opening anything.

| key | does |
|---|---|
| `j` `k` or `↑` `↓` | move · `g` / `G` jump to the ends |
| `l` `→` `⏎` | go in — on a paper, **open the PDF** |
| `h` `←` `esc` | go back up |
| `/` | search — `esc` leaves it, `ctrl-u` clears |
| `o` | open the PDF without leaving the row |
| `a` | attach to the directory you launched from |
| `y` | copy the BibTeX entry |
| `t` | copy "Title — Authors" |
| `b` | copy the abstract |
| `d` | forget from the inbox, after confirming |
| `q` | quit |

The palette is [Rosé Pine](https://rosepinetheme.com) throughout — foam for the
inbox and identifiers, gold for projects and years, iris for tags, pine for
where a paper is filed. The only background ever painted is the bar under the
cursor, so a transparent terminal stays transparent everywhere else.

Search is fuzzy over title, authors, journal and tags, **and over the full
text**, loaded in the background so the browser is usable immediately and
deepens as it goes. Metadata hits outrank body hits, so a title match beats a
word buried on page nine. Field filters share the same box:

```
fetchpaper inbox "tag:vision author:ho year:>2020 diffusion"
```

`tag:` `author:` `type:` and `year:` (with `>` or `<`) are exact; everything
else is fuzzy. Piping the output falls back to a plain list.

**Attach.** A paper in the inbox is attached to a project by naming it:

```bash
cd ~/thesis/ch3
fetchpaper add glauert
```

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
| **Inbox** | `~/.local/share/fetchpaper/inbox` | one copy of everything you own |
| **Project** | wherever you work | hardlinks to it, plus your notes |

Override the inbox with `FETCHPAPER_LIBRARY`.

"Inbox" means the complete collection, not a pile to empty. A paper attached to
no project is not pending — it is simply unattached.

Projects hold **hardlinks**, not copies and not symlinks: one copy on disk, but
a real directory entry. `git`, `cp`, `tar` and `rsync` all carry the content, so
a cloned project needs no inbox — while an annotation made in one project is
visible from every other, because it is literally the same bytes.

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

The index at `<inbox>/.index.json` is a cache. Delete it and run
`fetchpaper reindex`; nothing is lost, because nothing lives only there.

## Status

Working: the connector, the command line, storage, `contents.md`, search,
export, and the terminal-only acquisition path (arXiv, Crossref, OpenAlex).

Not built yet: highlight harvesting from Okular, first-page thumbnails in the
picker, full-text fuzzy search, clipboard actions, `remove`/`forget`, and
systemd socket activation so `serve` wakes on demand instead of running.

## License

MIT. See [LICENSE](LICENSE).
