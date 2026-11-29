# Paper Fetch — Architecture

> **Status.** Sections 1, 2, 9–12 are current, with two amendments marked in
> place. Sections 3, 5, 6.3 and 7 are summaries pointing at
> [CONNECTOR.md](CONNECTOR.md) and [STORAGE.md](STORAGE.md), which hold the
> detail. Section 8 records a decision that was reversed, and why.

Status: design document. Describes *what* the system is and *why*, not how it is
implemented. No implementation language is assumed.

---

## 1. Philosophy

Paper Fetch is a reference manager built on one commitment:

> **The data must outlast the tool.**

Every design decision is tested against a single question:

> *If the binary is deleted tomorrow and never replaced, what do I still have?*

The answer must always be: **everything that matters**, in formats a human can
read and edit with no special software.

This is the Obsidian principle applied to research papers. Zotero, Mendeley and
most alternatives store papers in an opaque database with hashed filenames. When
the tool dies, the library is a puzzle. Paper Fetch stores plain files in
ordinary directories, and the tool is merely a convenience over them.

### 1.1 The second commitment

> **Papers live with the work, not in a central library you must configure.**

You `cd` into the project you are writing and the paper lands *there*. The
filesystem is the organisation. There is no "which library?" question, no
configuration file to set up, and no central store your projects depend on.

Clone the project repository on another machine and the papers come with it.

### 1.2 Consequences of the two commitments

These two rules, held strictly, generate most of the architecture:

- No proprietary database as the source of truth
- No symlinks into a central store — projects hold real files.
  **Amended; see STORAGE.md.** *Hardlinks* are permitted. The purpose of this
  rule was that a project must never depend on a central store, and a hardlink
  satisfies it: the file is real, `cp` and `git` carry its content, and the
  data survives deletion of the inbox entry. A symlink does not.
- Any index is a **rebuildable cache**, never the truth
- Metadata is human-readable and human-editable
- The tool must never destroy a hand edit
- Every directory is self-describing to someone who has never heard of the tool

---

## 2. Design principles

**P1 — Plain files, always.**
PDFs, Markdown notes, structured metadata, extracted text. Nothing else.

**P2 — The index is a cache.**
Any global index exists to make search fast. Deleting it must lose nothing. It
can always be rebuilt by walking the filesystem.

**P3 — Hand edits are sacred.**
If a user edits a metadata file, the tool preserves that edit, including fields
the tool does not recognise. A tool that silently drops unknown fields does not
truly use a plain-text format; it merely stores one.

**P4 — Never write per-site scrapers beyond a hard cap.**
Work whose cost scales with the number of websites is a maintenance treadmill.
Prefer standards that work everywhere.

**P5 — Degrade, never fail — except for the document itself.**
Every enhanced path has a fallback. The worst outcome of a failed enhancement is
the baseline result, never an error.

**Amended; see CONNECTOR.md.** This does not extend to the PDF. Applied to a
failed download it produces a metadata-only entry reported as a success — a
green tick over an empty directory — which was the single largest reason the
tool stopped being used. A capture without its document is a failure, reported
as one. Degrade on abstracts, BibTeX and extracted text; never on the paper.

**P6 — Separate the durable from the disposable.**
Components that rot (site scrapers, browser extensions) must be optional layers
over a core that works without them.

**P7 — Capture is cheap, filing is deliberate.**
The two decisions happen at different times because they have different costs.
Never force a filing decision at capture time.

---

## 3. Two places

Superseded. See [STORAGE.md](STORAGE.md).

There were three places — inbox, library, project — and now there are two. The
staging inbox is gone: a paper you have not filed is simply a paper with no
project, which the collection already represents. The remaining places are the
**library** (called the inbox until November 2026), holding one copy of
everything you own, and a **project**, holding hardlinks to it plus your notes.

---

## 4. Directory layout

### 4.1 A paper directory

Identical in the library and in project directories, except that library entries
never contain notes.

```
Ho_2020_Denoising_Diffusion_Probabilistic_Models/
├── paper.pdf        the durable, citable artifact
├── info.yaml        structured metadata, human-editable
├── fulltext.md      extracted text: prose, reflowed, with math
├── figures/         extracted figure images
├── ref.bib          generated citation entry
└── notes.md         your writing — project directories only
```

Consistency matters more than elegance. The same five names in every directory
mean a human or an agent can generalise from one example to the whole library.

### 4.2 The project table of contents

A project directory also holds one file that is not about a single paper:

```
~/thesis/ch3/
├── contents.md          the reading list, grouped by tag
├── Ho_2020_Denoising_.../
└── Kober_2013_Reinfor.../
```

`contents.md` lists every paper filed in that directory, grouped under its tags,
with each paper's title, authors, abstract and citation entry. It exists because
a directory of directories is not a reading list: you can see *that* you have
eleven papers without seeing *what* they are. The table of contents is the view a
person — or an agent given the folder, or a reader browsing the repository on a
forge — can read without running anything.

It is append-only. The tool inserts papers it has not yet listed and touches
nothing else, so prose, reordering and sections of your own invention survive
indefinitely. Each entry carries an invisible marker claiming it; that marker,
not position in the file, is what the tool matches on, so a moved entry stays
moved. This is principle P3 applied to a file that is necessarily rewritten over
time: the unit of immutability is the entry rather than the file.

A paper with several tags is written out in full under one of them and linked
from the others. The full entry goes under a tag the user chose in preference to
one a resolver attached, because the document is for the reader and the reader's
own vocabulary should organise it.

### 4.3 Metadata file

`info.yaml` holds the paper's identity and provenance. Its notable fields:

- **identity** — DOI, arXiv ID, or content hash; drives deduplication
- **bibliographic record** — structured, with authors as separate given/family
  parts rather than a single joined string
- **tags** — assigned at capture, editable forever
- **provenance** — which resolver supplied the metadata, which extractor
  produced the fulltext, and a confidence marker
- **cross-references** — `used_in` in the library, `library_id` in projects

Provenance is what makes the library improvable. Recording that a paper's text
came from the weakest extractor means you can find and re-process exactly those
papers when a better one becomes available, instead of guessing.

### 4.4 The global index

A single cache file recording every paper the tool has ever seen and where the
copies are.

It powers cross-library search, duplicate warnings at file time, and whole-corpus
citation export. Per **P2** it is disposable: delete it and it rebuilds by
walking the filesystem. Nothing may exist only in the index.

---

## 5. The extractor

Superseded. See [CONNECTOR.md](CONNECTOR.md).

We no longer ship a browser extension. The Zotero Connector is installed
unmodified and talks to us over its own local protocol, which brings ~760
community-maintained site translators and, decisively, downloads the PDF inside
the browser with the user's own session and institutional access.

This is P4 and P6 taken seriously rather than admired: acquisition is the layer
that rots, so it belongs to someone else.

---

## 6. The command-line tool

### 6.1 Responsibilities

| Area | What it does |
|---|---|
| Acquire | Fetch a paper from a URL or accept a local file |
| Resolve | Turn an identifier into authoritative metadata |
| Extract | Produce readable fulltext and figures |
| File | Move inbox → library, copy library → project |
| Search | Query across the whole corpus |
| Maintain | Repair links, re-extract, report problems |

### 6.2 Core operations

**Filing.** Run inside the destination project. Presents a searchable list of
everything available — inbox *and* library together — with real titles and
authors drawn from metadata rather than filenames. Filter as you type, mark
several, confirm. Multiple selection matters because filing tends to happen in
batches rather than one paper at a time.

The list is drawn without painting any background, so a terminal configured for
transparency keeps it; position and selection are indicated by a marker and by
weight instead of by a highlight block. Where there is no terminal to draw on,
the same selection step degrades to a plain numbered list, which keeps the
command usable from a script.

Because the command runs *in* the destination, it never asks where to put
things. The working directory is the answer.

Non-interactive forms exist for scripting: file the most recent capture, file
everything, or file a single unambiguous match by name.

**Session mode.** Arms the tool to the current directory for a bounded period.
While armed, new captures are filed automatically into that project as they
arrive, with a live log.

This suits focused literature sessions: arm once, capture many, all land in the
right place. It carries a real risk — arming is invisible from the browser, so a
forgotten session silently mis-files papers, which is worse than leaving them
unfiled because it is invisible. Mitigations are mandatory: automatic expiry,
a foreground process tied to a visible terminal, loud per-file output, and an
undo operation.

Session mode is an **opt-in accelerator**, never the default. When nothing is
armed, captures wait safely in the inbox.

**Status and search.** Report pending captures, unfiled items, papers in the
current project, and broken cross-references. Search spans the entire corpus —
including unfiled inbox items, so that the backlog remains useful rather than a
black hole.

**Maintenance.** Prune dead cross-references, re-link moved projects, re-extract
papers whose text came from a weak extractor, and list papers whose metadata
resolved with low confidence so they can be corrected by hand.

### 6.3 Guarding against inbox rot

Superseded — the concept dissolved. An inbox that is the permanent collection
rather than a staging area cannot rot; there is nothing to drain.

---

## 7. Acquisition and extraction

Partly superseded. See [CONNECTOR.md](CONNECTOR.md).

§7.1's resolver chain survives only for the terminal path — `fetchpaper add`
given a URL, a DOI or a file, for when there is no browser in the loop. Its
per-site resolvers are gone; the translators replace them.

§7.2's extractors are unchanged: `pdftotext` to `fulltext.md`.

§7.3's translators are no longer ours to write.

The lesson §7.1 recorded is worth keeping, because it is why the rest changed:
there is a steep cliff between metadata *resolved from an authority* and
metadata *guessed from the page*. A scanned NACA report OCRs its own page
header into a title. No amount of heuristic work crosses that cliff; an
identifier does.

---

## 8. Reversed: a local companion service

**Originally rejected.** The objections were that it requires a listening
socket, an authentication scheme to stop arbitrary web pages writing files to
disk, a second process with its own lifecycle and failure modes, and network
code in the extension — a large amount of the least enjoyable kind of
complexity for a personal tool.

That section also named the condition for changing its mind:

> **Revisit if** real use shows the lack of in-browser feedback is the dominant
> friction.

**The condition occurred.** Real use stopped altogether. The reported friction
was "finding the paper and then attaching it to a project feels like double
work" — which is precisely the missing in-browser destination choice.

The four objections, answered rather than ignored:

| objection | answer |
|---|---|
| a listening socket | systemd socket activation: the port is held, no process resident |
| an authentication scheme | written down and enforced — see CONNECTOR.md, "The listener is a write endpoint" |
| a second process and its lifecycle | systemd's, not ours; `status` reports whether it is reachable |
| network code in the extension | **void** — we write no extension. Zotero's already contains it |

The fourth is the one that actually changed. The original analysis assumed we
would write the browser half. Using the Zotero Connector removes that premise
entirely, and with it most of the cost.

Session mode (§6.2), the mitigation this section preferred, was never built.

---

## 9. Designed for agents

The properties that make the library durable also make it machine-readable. This
is not a separate design goal — it is the same one.

**Why the layout suits automated tools:**

- **Plain files.** Reading the library requires no database driver, no schema
  knowledge, no API, no credentials, and no coordination with a running process.
- **Project-scoped by construction.** A tool working in a project directory sees
  exactly that project's papers. Relevance is a property of the filesystem, not
  something that must be computed. A central library would require retrieval and
  ranking to achieve the same thing.
- **Notes beside sources.** Your interpretation and the original sit in the same
  directory, so both are available without assembly.
- **Extracted text as a first-class file.** Searchable by ordinary text tools
  across the whole corpus, with no parsing step.
- **Structured metadata** removes guesswork about titles, authors and dates.
- **Predictable, identical paths** in every directory allow generalisation from a
  single example.

**Supporting conventions:**

- A descriptive file at the library root explaining the layout, so the structure
  can be understood by reading one file rather than inferred.
- A machine-readable export for cases where structured output beats parsing.
- Optionally, exposing library operations through a standard tool-interface
  protocol, so any agent can search and read the library without reimplementing
  filesystem traversal. Cheap to add once the core operations exist.

**Boundary:** never optimise for machines at the expense of humans. Machine-only
formats and derived indexes such as semantic embeddings are permissible only as
**rebuildable caches** (**P2**). A library that can only be queried through one
model's representation fails the durability test badly.

---

## 10. Non-goals

Explicitly out of scope, permanently:

- **A PDF reader with annotation sync.** Use an existing reader; the files are
  ordinary PDFs.
- **A synchronisation service.** Projects are directories; sync them however you
  already sync directories.
- **Word processor integration.**
- **Comprehensive per-site scraping.** See **P4**.
- **Competing on extraction quality.** That field is crowded and well funded.
  The role here is to *orchestrate* the best available source, benefiting from
  improvements without competing in them.
- **Group libraries and collaboration.**

The differentiators are the two commitments in §1, not feature breadth.

---

## 11. Known limitations

Stated plainly, because every tool in this space shares them:

- **Closed-access full text** is bounded by legal and commercial reality, not
  technical capability. Expect excellent results on open preprints, good metadata
  everywhere, and mediocre full text on closed publishers.
- **Documents with no identifier** — older papers, grey literature, theses, some
  proceedings — require manual metadata entry. The response is to make correction
  painless and to surface which entries need it, not to pretend it is solved.
- **Duplication across projects** is accepted deliberately, in exchange for
  self-contained portable projects. It is made safe by confining mutable content
  to one location, and visible by warning at file time.
- **Session mode can mis-file** if left armed. Mitigated, not eliminated.
- **The extension will eventually break.** Planned for: the core works without it.

---

## 12. Open questions

Deferred until real usage provides evidence:

- Whether in-browser destination feedback matters enough to justify §8.
- Whether any site-specific rules prove necessary at all, once universal parsers
  are in place.
- Where general, non-project-specific notes about a paper belong — currently
  nowhere, to protect the single-location rule for mutable content.
- How aggressively to prune the inbox, and whether pruning should be automatic.

These are deliberately unresolved. They depend on observed behaviour rather than
reasoning, and premature answers would be guesses.
