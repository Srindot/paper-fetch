# The life of a paper

Status: built. Remaining gap: Okular highlight harvesting (see below). Companion to CONNECTOR.md, which covers how a
paper arrives. This covers everything after.

Supersedes the three-place model (inbox / library / project) in ARCHITECTURE.md
§4. There are now two places.

## The flow

1. **Capture.** You find a paper in the browser and save it with tags and an
   optional note. The extractor translates the page and downloads the PDF with
   your own session. See CONNECTOR.md.
2. **Library.** Exactly one copy is stored, with its text extracted to Markdown.
3. **Read.** `o` in the browser (or `fetchpaper open <query>`) opens it in
   Okular, as a tab in the window you already have open. Harvesting your
   highlights back into the library is planned but not built yet.
4. **Cite.** In a project you run `fetchpaper add <query>`, which links the
   paper into that project's reference directory and writes it into
   `contents.md`.
5. **Use.** In the browser, `y` copies the cite key, BibTeX, a reference, the
   title, the authors, the abstract and more, and `l` lets you copy any single
   field.
6. **Remove.** From a project, or from the library entirely — the latter only
   after being told what still references it.

## Two places

**The library** — `~/.local/share/fetchpaper/library`, one directory per paper:

    Kuchel_1929_Autogenous_welding_in_airplane_construction/
      paper.pdf          the document, byte-for-byte as downloaded
      fulltext.md        extracted text, reflowed and searchable
      info.yaml          metadata, yours to edit
      ref.bib            retrieved BibTeX
      annotations.json   highlights harvested from Okular
      highlights.md      the same, as readable text
      thumb.png          first page, cached for the browser
      citations.json     what it cites and what cites it, from OpenAlex, once fetched
      notes.md           only for a paper attached nowhere yet: the note typed at save time
      provenance.yaml    where all of the above came from, incl. raw Zotero JSON

**A project** — wherever you work. Papers live on the project's shelf,
`literature_survey/`, so they never scatter among its chapters and source:

    ~/thesis/ch3/literature_survey/
      contents.md          every paper here, grouped by tag
      Kuchel_1929_Autogenous_welding_in_airplane_construction/
        paper.pdf          ┐
        fulltext.md        │ hardlinks into the library: one inode,
        info.yaml          │ a name here and a name in the library
        ref.bib            ┘
        notes.md           your writing — a real file, local to this project
        provenance.yaml    this copy's own history

Standing anywhere inside a project — its root, its shelf, or one paper's
directory — means that project.

**A note on the name.** "Library" normally means a staging pile you empty. Here
it means the opposite: the complete, permanent collection of everything you
own. A paper with no project is not pending — it is simply unattached. The
word is the one in use for this tool; the definition is this paragraph.

This is also why there is no separate staging area. The old design had an
library for "I want this but do not know where it belongs yet"; that is just a
paper with no project, which the library already represents. Accordingly the
extractor's destination list offers **"library only" first**, so capture never
forces a filing decision you cannot yet make.

`info.yaml` records `used_in`, so the library always knows which projects a
paper is attached to, and `fetchpaper list` prints them.

The split between the two places is: **highlights are global, notes are
local.** What struck you in the paper is a property of the paper and belongs in
the library. What you are arguing in chapter three is a property of the project.
Conflating them is what forces other tools to choose between a shared library
and per-project context; keeping them apart means we need neither compromise.

## Decision: hardlinks, not symlinks

The original design gave each project an independent copy. That is wrong for
one decisive reason: **annotations do not propagate.** Highlight a paper in one
project and the other copies know nothing about it. With one copy and
highlighting as a first-class feature, independent copies cannot work.

Symlinks are the obvious fix and are also wrong. Git stores a symlink as a
symlink, so cloning a project on another machine yields dangling links into an
library that is not there — which breaks the promise the README leads with.
Backup tools that do not follow links silently archive nothing. Windows needs
elevated privileges to create them.

**Hardlinks give both properties.** One copy on disk (one inode), but a real
directory entry in the project: git stores the content, clones work, backups
work, and annotations are shared because it is literally the same bytes.

Accepted in exchange:

- the library and the project must be on the same filesystem
- a fresh `git clone` materialises independent files rather than links, which
  is correct on a different machine but means link structure is not itself
  preserved
- a program that writes by replace-then-rename would break the link; nothing
  in our flow does, because the PDF is never modified in place

No command is needed to turn a project's links into independent copies for
archiving or handing on: `cp -r`, `tar` and `git` already do that.

**The README's promise survives intact.** Hardlinks are indistinguishable
from ordinary files to `cp`, `git`, `tar` and `rsync` — all of them store
content, so a copied or cloned project carries real papers and needs no library.
Verified for both `cp -r` and `git clone`. What a copy loses is only the
deduplication, which is the correct outcome on another machine.

A useful consequence: the data lives as long as any link to it does, so
`fetchpaper forget` removing the library entry does not destroy a project copy
that still points at the same inode.

## Decision: annotations live beside the PDF, not inside it

Okular stores annotations by default in a `docdata` XML outside the document,
keyed by file size and name. Since 0.15 with Poppler 0.20+ it can also write
them into the PDF.

We use neither as the store of record:

- **Okular's `docdata`** is outside the library, invisible to backup, and keyed
  on a filename we control and may change.
- **Embedding into the PDF** means the stored copy is no longer the document as
  published. Its bytes change every time you read it, it stops being
  reproducible, and it breaks the hardlink the moment a writer replaces it.

The plan is to harvest annotations when Okular closes into
`annotations.json` and `highlights.md`, so the PDF stays pristine, the
highlights are plain text, they survive this tool, and they become the best
search signal in the system. **Not built yet:** for now Okular keeps
annotations in its own `docdata`.

## Decision: no document, no entry

A paper with no PDF is a failed capture, not a partial one, and nothing is
written. The reasoning and the recovery path are in CONNECTOR.md. Stated here
because it is a storage invariant: **every directory in the library contains a
`paper.pdf`.** Nothing else has to check for its absence.

## Duplicates: deliberately dumb

If a capture's DOI or arXiv ID already exists in the library, say so and store it
anyway. No merge command, no identity heuristics, no near-match prompting.

The hard case — an arXiv preprint and its published version being the same work
under two DOIs — is not worth automating for a single user who can see both
entries and delete one. Revisit only if it becomes a daily annoyance.

## Item types

Zotero items carry an `itemType`: `journalArticle`, `book`, `bookSection`,
`thesis`, `report`, `conferencePaper`, `preprint`, `webpage`, `dataset`,
`standard`, and roughly thirty more. Store it verbatim in `info.yaml` and
filter on it in the browser's search:

    type:book

No further modelling. The type is Zotero's vocabulary, not ours, and inventing
a parallel one would only lose information.

## Removing

With one copy, deletion is the only irreversible operation here, so it is
explicit at both levels:

- `fetchpaper remove <query>` unlinks the paper from the current project and
  drops its `contents.md` entry. The library is untouched.
- `fetchpaper forget <query>` deletes it from the library. It first lists every
  project in `used_in` that still references it and asks before deleting
  (`-y` skips the question; with no terminal it refuses).

## Project actions

Copying happens in the browser, through `wl-copy` or `xclip` (or the
terminal's own clipboard over SSH). `y` opens a menu: cite key, `\cite{…}`,
BibTeX, a formatted reference, title, authors, abstract, DOI link, Markdown
link, PDF path, or the PDF file itself. `l` enters a paper's fields, and `y`
there copies just that one. Marked papers (`space`) are copied together.

`contents.md` is unchanged from the current implementation: append-only,
grouped by tag, carrying title, authors, abstract and BibTeX, with hand edits
preserved.

## Finding a paper

**The picker shows a thumbnail.** `pdftoppm` is already a dependency via
poppler, and the first page is rendered once and cached as `thumb.png`.
Rendering goes through the kitty graphics protocol. Outside kitty, or when
output is piped, it degrades to the plain list — a thumbnail is never
load-bearing.

**Search covers the whole corpus, not just metadata.** Today `index.Search`
substring-matches title, authors, journal, tags and identifiers, and never
reads the `fulltext.md` it went to the trouble of extracting. The corpus
should be:

| field | weight |
|---|---|
| your highlights | highest |
| title, authors, tags | high |
| abstract | medium |
| full text | low, but present |

Ranking your own highlights first is the part worth building. What you
bothered to mark is the strongest available signal of what you meant, and no
other reference manager searches it well.

Query surface, one box:

    fetchpaper search tag:vision author:ho year:>2020 diffusion

with fuzzy matching on the free terms — `internal/cli/fuzzy.go` already exists
— and results showing the **matching snippet in context** rather than only a
title, so you can tell which of four hits is the one you want.

## Concurrency

The index is one file listing every paper. Two processes that read it, each
add an entry, and each write it back will lose one of the two: the paper is on
disk and missing from search until the next `reindex`.

This became likely under socket activation, where a browser capture and a
terminal command really are separate processes. Every index write now takes an
advisory lock beside the index and rebuilds from disk, and saves go through a
temporary file and a rename, so a reader never sees half an index. A corrupt
index is rebuilt rather than loaded as empty, which used to let the next save
erase it.

## Carried-over defects — fixed

Two bugs from the earlier code review survived the redesign. Both are fixed:

- **Tags diverge.** They are stored both in `info.yaml` and in the index, which
  can disagree, and filing a paper into a second project can destroy the tags
  the first project set. This matters more now: tags arrive from the browser
  and are the primary organising axis.
- **`fetchpaper tag` deleted `info.yaml` before writing its replacement.** A
  failed write lost the file — and in this design that is the only copy.

The fix for both is the same: `info.yaml` is hardlinked into every project, so
there is one record rather than copies that can diverge, and it is edited with
`paper.UpdateInfo`, which changes the YAML node tree — comments, key order and
unknown fields survive — and writes in place, because a rename would split the
hardlink.

The other five were in the picker, which this design deletes.

## Not doing

**No migration.** The twelve directories presently under
`~/projects/Spin_drone-controller/lit_survey/` are test data. Nothing reads or
rewrites them, and no command touches them unless run deliberately.

## Open questions

- Whether `notes.md` should also be searchable, or kept out so that searching
  your sources is not polluted by searching your drafts.
- Whether a paper may be linked into a project under more than one name.
