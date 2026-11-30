# Paper Fetch

A terminal reference manager where the papers live with the work.

Save a paper in your browser and it lands as plain files: the original PDF,
its text as Markdown, a readable record and a BibTeX entry. No database,
nothing that stops making sense when the tool goes away.

```
~/thesis/ch3/
└── literature_survey/
    ├── contents.md            every paper here, grouped by tag
    └── He_2016_Deep_Residual_Learning_for_Image_Recognition/
        ├── paper.pdf          ┐
        ├── fulltext.md        │ hardlinks to the one copy in your library:
        ├── info.yaml          │ retag or correct it anywhere, every project sees it
        ├── ref.bib            ┘
        ├── notes.md           yours, local to this project
        └── provenance.yaml    where it all came from
```

Design notes: [CONNECTOR](docs/CONNECTOR.md) · [STORAGE](docs/STORAGE.md) ·
[ARCHITECTURE](docs/ARCHITECTURE.md) (the original plan, partly superseded).

## How it works

The **Zotero Connector** browser extension does the hard part: about 760 site
translators identify the paper, and it downloads the PDF using your own login
session. It hands both to whatever answers on `127.0.0.1:23119`, and
fetchpaper answers. You don't need the Zotero app.

There are two places a paper can be:

- **The library** (`~/.local/share/fetchpaper/library`): one copy of
  everything you own.
- **A project**: any directory you work in. Its `literature_survey/` shelf
  holds hardlinks into the library, plus your notes for that project.

A paper attached to no project isn't pending; it's simply unattached.

## Install

Needs Go 1.26+ to build (it fetches the patched 1.26.11 toolchain itself), and poppler (`pdftotext`, `pdftoppm`, `pdfinfo`) at
runtime.

```bash
sudo apt install poppler-utils      # or: dnf install poppler-utils / pacman -S poppler
make install                        # builds into ~/.local/bin
fetchpaper service install          # wake on save, sleep otherwise (systemd)
```

Then install the **Zotero Connector** extension in your browser.

`service install` sets up a systemd user socket: systemd holds the port, starts
fetchpaper when the browser saves something, and fetchpaper exits after five
idle minutes. `fetchpaper service status` shows its state. Without systemd, run
`fetchpaper serve` in a terminal.

**Okular.** Papers open in Okular with `--unique`, so they share one window. To
get one tab per paper, turn on *Settings → Configure Okular → General → Open
new files in tabs*, or run:

```bash
kwriteconfig5 --file okularpartrc --group General --key ShellOpenFileInTabs true
```

Switch tabs with `Ctrl+.` and `Ctrl+,`. `FETCHPAPER_READER` picks a different
viewer.

## Saving papers

Click the extension's save button. Its popup lets you:

- **Tag** the paper. Tags autocomplete from the ones you already use. Press ⏎
  or type a comma after each one, because spaces stay inside a tag.
- **Write a note**: why you saved it.
- **Pick a destination**: the library, or one of your projects.

Edits in the popup still count after the PDF has landed. The save stays open
for ten minutes, and removing a tag removes it again.

**Your tags are only yours.** Publisher pages also supply their own terms
(IEEE index keywords, arXiv subject classes). Those are kept separately as
`keywords` in `info.yaml`: searchable and shown in the preview, but never mixed
into your tags.

**No PDF, no paper.** If the PDF doesn't arrive, nothing is saved and you're
told so. Save the file by hand and run `fetchpaper add <file>`.

## The browser

Run `fetchpaper` with no arguments.

```
 fetchpaper › library                                   gl library 5   gp projects 2   gt tags 6
   library    5 │  ⠹ A Robust Controller Design Method…  ━━━──────  12s │    ┌─────────────┐
   projects   2 │  ┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄┄ │    │ first page  │
   tags       6 │  Numerical Analysis of Glauert Inflow…  ▌12 ★4  ch3 │    │ of the PDF  │
                │  Principles of helicopter aerodynamics…      ★2  ch4 │    └─────────────┘
                │  What is YOLOv8: An In-Depth Exploration…        ch3 │ Numerical Analysis of
                │                                                       │ Glauert Inflow Formula…
                │                                                       │  Marjan Dodic et al. · 2023
                │                                                       │  doi:10.3390/aerospace10030238
                │                                                       │  stopped at p. 12 of 31 ━━━━───
                │                                                       │  #rotor  #inflow
  LIBRARY ▸ 5 papers                                          newest   ? help   1/5
```

The left column always holds **library**, **projects**, **tags** and
**digest**. In projects, the directory you're standing in comes first.

**The keys are always on screen.** The line above the status bar lists what
you can do right now, and it changes with what you're doing: browsing a
list, inside a paper's fields, in the citation tree, typing a search,
editing tags. The most useful keys come first, `?` shows them all, and
clicking a key in the bar runs it.

- **It updates live.** Press save in the browser and the paper appears at the
  top straight away, with a moving bar while the browser downloads the PDF.
  It's a moving bar, not a percentage: the extension never reports how far
  its download has got.
- **`o` opens the PDF in Okular.** Opening an unread paper marks it *reading*.
- **Bookmarks are automatic.** Okular remembers the page you closed a paper
  on. fetchpaper reads that and shows *stopped at p. 12 of 31*.
- **`l` goes into a paper.** It shows each field: title, authors, DOI,
  abstract, notes, BibTeX, files. `y` copies just the selected field and `⏎`
  opens it.
- **`y` is a copy menu**: cite key, `\cite{…}`, BibTeX, a formatted reference,
  title, authors, abstract, DOI link, Markdown link, the PDF path, or the PDF
  file itself.
- **`t` edits tags**, with completion from the tags you use.
- **`c` opens the citation tree.** A column on the right lists what the
  paper cites, and `tab` turns it round to what cites it. `l` unfolds any
  paper in it into *its* references, fetched as you go, so you can walk back
  to the foundations of a field or forward to the newest work. Papers you
  already own are drawn in a different colour with a tick, and `⏎` jumps to
  your copy. For the rest, `y` copies *Title — Authors*, `u` copies the link
  and `Y` the title; `⏎` opens the link and `s` searches Google Scholar.
- **`w` shows who wrote it.** The citation column's third tab lists the
  paper's authors with their institution and how much they have written; `l`
  on one lists all their papers, most cited first, with the ones you already
  have ticked and counted. Each of those unfolds into its references like any
  other paper. On an author, `y` copies the name, `u` their profile link and
  `s` searches Google Scholar's author pages.
- **`space` marks papers**, so copying, tagging, attaching, status and ratings
  apply to all of them at once.
- **Links are clickable** and the mouse works. Hold shift to use your
  terminal's own text selection.

| key | does |
|---|---|
| `j` `k` · `gg` `G` · `ctrl-d` `ctrl-u` | move |
| `l` `⏎` · `h` `esc` | go in · go back |
| `gl` `gp` `gt` `gd` `gs` `tab` | library · projects · tags · digest · search |
| `s` | search everything you have |
| `/` | filter the list in front of you |
| `o` · `O` | open the PDF in Okular · open something else |
| `y` | copy menu, or copy the selected field |
| `t` | edit tags |
| `c` | citation tree: `l` unfold, `h` fold, `y` copy, `u` link |
| `w` | the paper's authors: `l` lists their papers |
| `S` | search all papers and researchers (h-index and the rest) |
| `r` · `1`–`5` `0` | reading status · rating |
| `space` `ctrl-a` | mark · mark all |
| `a` · `d` | attach here · remove / forget |
| `n` · `e` | edit notes · edit `info.yaml` |
| `,` · `p` | sort · hide the first page |
| `W` | Google Scholar, on a paper or researcher from the web |
| `?` `R` `q` | help · reload · quit |

### Search and filter

**`s` searches everything you have.** It's the **search** tab beside
library · projects · tags · digest (`gs`), and `s` from anywhere opens it
ready to type. Results come as you type, grouped by what matched:

```
PAPERS 3        title, authors, abstract, journal, tags, full text
AUTHORS 2       ⏎ lists their papers (h goes back to the search)
TAGS 1          ⏎ opens the tag
KEYWORDS 2      ⏎ lists the papers carrying it
PROJECTS 1      ⏎ opens the project
search everything published for "…"   (OpenAlex, as S)
```

`↑` `↓` choose while typing and `⏎` goes. `esc` leaves the results to browse
with `j` `k`, and `/` types again. `o` and `y` work on a paper result.

**`/` filters the list in front of you**, as in yazi: the papers in the
library, a project or a tag, the projects, the tags, or the digest. The text
field sits at the bottom left. A filter belongs to its list: it clears when
you move to another, and `esc` clears it in place.

On papers, the filter and search understand prefixes, which can be combined:

```
inflow a:dodic y:2015-2023 rt:>=3 is:unread has:notes
```

| prefix | matches |
|---|---|
| `a:` | author |
| `j:` | journal or venue |
| `t:` | one of your tags |
| `kw:` | a publisher keyword |
| `type:` | item type: `report`, `preprint`… |
| `y:2020` `y:>2015` `y:2015-2023` | year |
| `rt:4` `rt:>=3` | rating |
| `is:read` `is:unread` `is:reading` `is:to-read` | reading state |
| `has:notes` `has:abstract` `has:doi` `has:arxiv` | what's present |

### Citations

Citations come from [OpenAlex](https://openalex.org), a free, open index that
has reference lists even for publishers that hide them elsewhere. Only the
paper's DOI is sent, or the OpenAlex id of a paper you unfold. Each list is
fetched once and saved: a paper's own as `citations.json` beside it, branches
you unfold in `<library>/.cache/openalex`. Walking back over the tree is
instant and works offline (`R` refreshes the branch under the cursor). Papers
in the tree are matched to your library by DOI, then by title.
The free tier has a small daily budget shared per network address; if you run
out, put a free key in `FETCHPAPER_OPENALEX_KEY`.

### Searching everything

`S` searches all published papers, not just yours, through
[OpenAlex](https://openalex.org) (about 250 million papers, every publisher).
Type a topic or a researcher's name and press `⏎`. Papers and researchers are
searched together, and `tab` switches between them.

- **Papers** come most relevant first, with year and citations. Ones you
  already own are ticked. `l` unfolds a paper into its references, `⏎` opens
  it in the browser to save with the extension, and `y`/`u` copy it.
- **Researchers** come with their record: h-index, i10-index, papers,
  citations, citations per paper over the last two years, institution,
  topics, ORCID, and a bar chart of citations a year. `l` lists their
  papers, most cited first.
- `/` searches again. `esc` closes.

This finds papers; it doesn't download them. Saving still happens in the
browser, where your university login reaches the PDF.

### Daily digest

`gd` opens today's arXiv in the categories you follow, ranked by how much each
preprint resembles your library. Your tags count most, then publisher
keywords, titles and abstracts. Words that are rare that day count for more,
and a paper by an author you've saved gets a boost. Each paper shows its match
score and the words that earned it (*matches your inflow · rotor · MPC*), so
you can see why it's near the top. Papers you already own are ticked.

The day reads as one list, in sections:

```
▾ #slam · #robotics                       13
    81%  Multi-Session LiDAR Loop Closure …
▾ like Nonlinear Model Predictive Control…  19
    82%  Differentiable Predictive Current Control …
▾ other close matches                       1
▸ below the line                          818
```

- **Each paper appears once**, under the tag whose papers it resembles most.
  Tags you always use together make one section. Until you've tagged much, a
  paper of yours can anchor a section too (*like …*).
- **Only the best 40 are above the line.** The rest of the day waits folded
  below it.
- **What you saw on an earlier day is left out.** The two-day window overlaps
  yesterday's, so without this half the list would be repeats. `a` brings
  them back.
- `l` folds or unfolds a section (remembered), `f` shows one topic only, and
  `h` on a paper goes to its heading.

`⏎` opens the paper on arXiv, where the browser extension saves it as usual.
`y` copies *Title — Authors*, `u` copies the link, `P` opens the PDF, `s`
searches Google Scholar, and `R` fetches again.

```bash
fetchpaper digest                          # the same list in the terminal (-a: seen too, -n: how many)
fetchpaper digest -cat cs.RO,eess.SY,cs.LG # choose what to follow (saved)
```

The default categories are cs.RO, eess.SY, cs.LG and cs.CV; the
[arXiv taxonomy](https://arxiv.org/category_taxonomy) lists the rest. Your
choice, the sections you folded and `show:` (how many go above the line) are
kept in `~/.config/fetchpaper/digest.yaml`. A fetch is reused for
six hours. Nothing but the category query is sent, and there's no account and
no AI model: the ranking is plain word statistics against your own papers.

## Your library in an AI assistant

`fetchpaper mcp` serves your library over the
[Model Context Protocol](https://modelcontextprotocol.io), so an assistant
such as Claude Code works from the papers you've actually saved instead of
citing from memory. Register it once:

```bash
claude mcp add fetchpaper -- fetchpaper mcp
```

The assistant then has these tools:

| tool | gives |
|---|---|
| `search_papers` | your papers matching a query, full text included, with the passage that matched |
| `get_paper` | metadata, abstract, tags, keywords, status, your notes from every project, BibTeX |
| `read_fulltext` | a paper's text, in chunks |
| `get_bibtex` | entries with your cite keys, ready for your `.bib` |
| `list_project` | the papers on the current project's shelf, with your notes |
| `list_tags` | your tags |
| `get_citations` | what a paper cites or what cites it, marking the ones you own |
| `add_tags` | the only tool that changes anything: tags a paper when you ask |

Ask it to *draft the related-work section from the papers in this project*
and it cites with keys that work in your LaTeX. Everything runs locally.
Only `get_citations` uses the network, and only when a paper's list isn't
cached yet.

## Command line

```bash
cd ~/thesis/ch3
fetchpaper add glauert                     # attach a library paper to this project
fetchpaper add -tag rotor,inflow glauert   # and tag it
fetchpaper add 10.1177/0278364913495721    # or fetch by DOI, arXiv id, URL or file
fetchpaper remove glauert                  # off this project; the library keeps it
fetchpaper forget glauert                  # out of the library; project copies keep working
```

`remove` and `forget` ask before doing anything, and say what they'll touch,
including notes you'd lose.

```bash
fetchpaper show | open | notes [terms]     # one paper: details, PDF, your notes
fetchpaper list [terms] [-tag T] [-l]      # list papers
fetchpaper search <terms>
fetchpaper tags                            # your tags, by frequency
fetchpaper tag <tag>... [-- dir]           # add tags (-tag removes)
fetchpaper status                          # what's here, and whether serve is up
fetchpaper contents [dir]                  # refresh contents.md
fetchpaper export [terms]                  # BibTeX
fetchpaper reindex                         # rebuild the index from disk
fetchpaper cleanup                         # papers needing attention; forget deleted projects
fetchpaper digest [-cat cs.RO,…]           # today's arXiv, ranked against your library
fetchpaper mcp                             # serve the library to an AI assistant
```

## Sharing a project

A project's `literature_survey/` holds real files, so `git push` carries its
papers. Clone someone's project (or your own, on a new machine) and run
`fetchpaper` anywhere in it:

```bash
git clone git@github.com:alice/thesis.git && cd thesis
fetchpaper        # ✓ this project is now one of yours · 23 papers added to your library
```

- **Every paper on its shelves joins your library**, with its tags and
  record (their `notes.md` stays with the project). At the top of a
  repository, every shelf in it is found (one per chapter, say).
- **The clone becomes one of your projects**, listed with its repository and
  author: `thesis/ch3   git Alice Smith  23`.
- **Nothing in the clone changes**, so `git status` stays clean. Files that
  are byte for byte the library's are linked to it, so they aren't stored
  twice.
- **A paper you already have keeps your tags.** Theirs don't merge into
  yours.
- **Delete the clone and the papers stay** in your library. Only the project
  goes. `fetchpaper cleanup` then forgets where it was.

## Your files

- **Hardlinks, not copies.** The PDF, `fulltext.md`, `info.yaml` and `ref.bib`
  exist once on disk, with a name in the library and a name in each project.
  `git`, `cp`, `tar` and `rsync` carry the real content, so a copied project
  needs no library, and brings its papers into yours (see above).
- **`info.yaml` is plain YAML**, and yours to edit. When fetchpaper changes
  tags, status or rating, it edits that one line in place, keeping your
  comments and any fields it doesn't know.
- **`notes.md`** belongs to its project. Nothing overwrites what you've
  written in it.
- **`contents.md`** is only ever added to. Prose and sections you write in it
  are left alone.
- **`.index.json`** in the library is only a cache. Delete it and run
  `fetchpaper reindex`.
- `thumb.png` (the first page), `citations.json` and everything in
  `.cache/` (unfolded citation branches, the day's digest) are caches too.
  `.pending/` holds markers for downloads still in progress.

`FETCHPAPER_LIBRARY` moves the library. Colours follow
[Rosé Pine](https://rosepinetheme.com); `NO_COLOR` or `FETCHPAPER_COLOR=never`
turns them off.

## Status

Working: saving from the browser, wake-on-demand, the browser, project shelves,
sharing projects through git,
tags and keywords, reading state and Okular bookmarks, the citation tree, the
daily digest, the MCP server, search, `contents.md`, export, and fetching from
the terminal.

Not built: pulling Okular highlights back into the library. Okular stores
highlights as page regions rather than text, so recovering the words means
matching those regions against the PDF's text layout.

Ideas taken from [bibiman](https://codeberg.org/lukeflo/bibiman) (copy and
open menus, browsing by tag) and [BibTUI](https://github.com/tgoelles/bib_tui)
(status and ratings in the record, prefixed search, OSC 52 clipboard).

## License

MIT. See [LICENSE](LICENSE).
