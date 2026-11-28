# Paper Fetch — Architecture

> **Status.** Sections 1 and 2 remain current, with the two amendments marked
> in place. Sections 3, 5, 6.3, 7 and 8 are superseded by
> [CONNECTOR.md](CONNECTOR.md) and [STORAGE.md](STORAGE.md), and will be
> rewritten once that design is built. They are kept, not deleted, because they
> record why the earlier decisions were made and what would justify reversing
> them — which is how the current design was arrived at.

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

## 3. The three places a paper can live

```
   ┌──────────┐        ┌──────────┐        ┌──────────────┐
   │  INBOX   │ ─move─▶│ LIBRARY  │ ─copy─▶│ PROJECT DIR  │
   └──────────┘        └──────────┘        └──────────────┘
   staging             canonical store     working context
   transient           permanent           where you write
```

### 3.1 Inbox — staging

A flat directory that receives captures from the browser extension. Transient by
design: things arrive here and leave.

It is flat, not organised by topic. Organisation lives in metadata, not in
directory names, so that a paper can carry several tags without the filesystem
having to choose one.

The inbox exists because of a hard browser constraint (see §5.3), not because it
is architecturally desirable. If that constraint is ever lifted, the inbox can
disappear without affecting anything downstream.

### 3.2 Library — the canonical store

Every paper ever captured, kept permanently, one entry per work.

Holds **only immutable content**:

- the original PDF, unannotated
- structured metadata
- extracted fulltext
- generated citation entry

It explicitly does **not** hold notes or annotations. This is the rule that makes
duplication safe: nothing mutable exists in two places, so nothing can diverge.

The library exists to make cross-project reuse instant. Starting a new chapter
that cites a paper you already have means a local copy, not a re-download.

Library directories are named for humans (`Author_Year_Title`), not by hash.
A hashed blob store would fail the durability test — navigable only by the tool
that created it.

### 3.3 Project directory — the working context

Where you are actually writing. Contains a **copy** of the PDF plus everything
mutable:

- your notes
- your annotations
- project-specific metadata, including a back-reference to the library entry

Real files, not links, so the project remains self-contained and portable.

### 3.4 What lives where

| Artifact | Inbox | Library | Project |
|---|---|---|---|
| PDF | transient | ✅ pristine | ✅ copy, annotatable |
| Structured metadata | sidecar | ✅ canonical | ✅ copy + back-ref |
| Extracted fulltext | — | ✅ | ✅ |
| Citation entry | — | ✅ | ✅ |
| **Notes** | — | ❌ never | ✅ **only here** |
| Tags | sidecar | ✅ | ✅ |

The single most important row is **notes**. Keeping mutable content in exactly
one place is what makes the copy-based model safe.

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

## 5. The browser extension

### 5.1 Why it exists

Not primarily for convenience. The browser can do three things no command-line
tool can:

1. **It is authenticated.** Institutional access, publisher sessions, and
   cookie-gated downloads all work because the request comes from a real logged-in
   browser. Sites that block automated downloads do not block it.
2. **It sees the page.** Publisher pages carry structured citation metadata in
   their markup that does not exist anywhere in the PDF. This is a *better*
   metadata source than the PDF will ever be.
3. **It sees the HTML full text.** Where a paper has an HTML view, the browser is
   already rendering it.

Point 2 is the important one. The extension is best understood as a **metadata
sensor** that happens to also download files.

### 5.2 What it does, per capture

One click produces:

- **The PDF** — the guaranteed artifact, works on any site
- **A metadata sidecar** — citation markup harvested from the page, the source
  URL, the capture timestamp, and any tags chosen
- **The page HTML**, when the page is a full-text view — opportunistic

Tags are chosen at capture. This is the only question asked, because topic is
knowable instantly while destination project often is not (**P7**). Tags are
offered as a picklist of previously used tags, so the vocabulary stays consistent
and selection stays fast.

### 5.3 Constraint that shapes everything

A browser extension can only write inside the browser's own download directory.
It cannot write to an arbitrary path.

This is why the inbox exists, and why the extension cannot file directly into a
project directory without a companion process listening locally. That companion
process was considered and rejected — see §8.

### 5.4 Fragility budget

The extension is the component most likely to break over time: extension APIs
change, review policies shift, sites redesign.

Therefore the command-line tool must remain **fully usable without it**. Passing
a URL or a local file directly must always work. The extension is a convenience
that can die without taking the workflow with it (**P6**).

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

Every inbox system dies the same way: capture is cheap, filing is expensive, the
backlog grows, and eventually the inbox is abandoned.

This design is unusually vulnerable to it, because an unfiled paper has *none* of
the system's value — it is not with a project, so it is just a file in a folder.
Where other tools degrade to "messy", this one degrades to "pointless".

Countermeasures, all load-bearing:

- **Context captured at save time.** Tags, source URL, abstract and date mean an
  old capture is as easy to file as a fresh one. This breaks the feedback loop
  where age makes filing harder, which makes the backlog grow, which makes filing
  harder still.
- **Unfiled papers remain searchable.** The backlog is an annoyance rather than a
  void.
- **The backlog is visible.** Pending counts surface in ordinary output.
- **Filing is one keystroke.** The searchable picker is a countermeasure, not
  polish.
- **Pruning is easy and guilt-free.** Bulk-review old captures and discard.

---

## 7. Acquisition and extraction

Three categories of component, deliberately separated because they have very
different lifespans.

### 7.1 Resolvers — identifier to metadata

An identifier is worth looking for *before* the document is opened, and in more
places than the two obvious ones. A publisher usually puts the DOI in the URL
it serves the paper from. A site that mints its own numbers — NASA's technical
report server is the example that matters for aerospace and rotorcraft work —
puts that number in the URL too, and answers an API keyed on it.

Both cases were originally missed, and the cost was not a worse record but a
qualitatively different one: a scanned 1929 report with no DOI fell all the way
through to reading its own OCR text and filed itself as "TECT I AL
Mi.'iORAITDUMS", OCR of a page header. One request to the catalogue returns
"Autogenous welding in airplane construction". The lesson is that the cliff
between "resolved from an authority" and "guessed from the page" is very steep,
so the chain should exhaust every identifier it can see before stepping off it.



Stable public APIs keyed on an identifier. Roughly seven exist and they change
rarely. This is the durable core of metadata handling.

| Identifier | Authority | Covers |
|---|---|---|
| DOI | Crossref | most published papers |
| DOI | DataCite | datasets, theses, repositories |
| arXiv ID | arXiv API | physics, CS, maths preprints |
| PMID / PMCID | PubMed | biomedical |
| any DOI | OpenAlex, Semantic Scholar | abstracts, references, alternate IDs |
| any DOI | Unpaywall | locating an open-access copy |
| ISBN | book catalogues | books and chapters |

**The DOI is the universal identifier**, not the arXiv ID. Publisher sites are
weak at full text but perfectly good at metadata, because they all resolve
through the same registries.

**Finding the identifier is the real work.** Where no identifier is supplied, it
is recovered from the page markup, from an identifier printed in the document, or
from embedded document properties. Failing all of those, a fuzzy bibliographic
search against a citation database can recover a match from the first page's
text. Once an identifier is known, authoritative metadata and a correct citation
entry follow directly — the citation entry is *retrieved*, never assembled by
hand.

**arXiv is a special case: a superset.** It is the only source offering
structured metadata, a citation entry, original typesetting source, semantic
HTML *and* a PDF. It is never scraped. It is also load-bearing beyond its own
domain: paywalled papers frequently have an arXiv copy of the same work, so
resolving a closed DOI to an open preprint returns the best possible source for
a paper that did not come from arXiv at all.

### 7.2 Extractors — bytes to readable text

A cascade, best source first, always with a guaranteed floor.

| Tier | Source | Quality | Availability | Cost |
|---|---|---|---|---|
| 1 | Original typesetting source | best | arXiv, mostly | one request |
| 2 | Semantic HTML | very good | arXiv, many publishers | one request |
| 3 | **Direct PDF text extraction** | adequate | **always** | instant, free |
| 4 | Vision-model reading of pages | good; best for maths and figures | always | slow, expensive, non-deterministic |

Tiers are **opportunistic upgrades over a solid floor**, not a ladder that must
be climbed. Tier 3 is the default fallback and will be the most-travelled path,
so its quality matters more than any other extractor.

Tier 4 sits *below* tier 3 in the default order despite producing better text,
because it is slow, costly and can fabricate content. It is an explicit,
on-demand upgrade for documents where the floor produced poor results.

**Text quality requirements for tier 3** — these determine whether the corpus is
actually searchable:

- Paragraphs reflowed, not frozen at the PDF's line wrapping. A phrase split
  across a line break is unfindable by search.
- Hyphenation at line ends rejoined, for the same reason.
- Multi-column reading order handled correctly.
- Running headers, footers and page numbers stripped.

**Mathematics.** Equations in a PDF are positioned glyphs, not expressions, and
direct extraction loses them entirely. Semantic HTML carries them as structured
markup, usually with the original source expression embedded — capturing that
expression yields compact, faithful mathematics. Typesetting source is better
still.

**Figures.** Extracted as image files alongside the text, with captions retained
in the text. Understanding a plot requires looking at it; the goal is to make the
image available and correctly associated, not to describe it.

**The PDF is always kept**, whatever tier succeeded. It is the citable,
page-numbered, durable artifact. Everything else is derived and regenerable.

### 7.3 Translators — page markup to metadata

The only component whose cost scales with the number of websites, and the only
one that rots. Kept deliberately minimal.

**Universal, effectively free:**

- Standard citation markup, emitted in the same shape by nearly every academic
  publisher. One parser covers the entire field.
- Structured linked-data annotations, where present.
- Generic readability extraction for article text — site-agnostic, imperfect,
  and acceptable because the PDF path has already succeeded.

**Bounded, and only if proven necessary:**

Site-specific rules are a last resort, subject to four constraints:

1. **Target platforms, not publishers.** Most journals rent a handful of shared
   publishing platforms, so one rule covers many journals.
2. **Write them only after logged evidence** that the universal parsers failed
   repeatedly on that platform. Never speculatively.
3. **Express them as data, not code** — matching rules in a configuration file
   shipped alongside the tool. Adding one must not require a rebuild, must not
   grow the codebase, and must be contributable by someone who cannot program.
4. **Failure degrades to the PDF path**, never to an error.

Constraint 3 is what makes a cap on their number safe: if each additional rule
costs a few lines of configuration rather than a maintenance commitment, the cap
stops being load-bearing.

### 7.4 Two pipelines, kept separate

**Metadata** and **fulltext** are different problems with different sources and
different failure modes. Conflating them — scraping one document for both — is
the root cause of most extraction bugs. They share nothing but the paper.

---

## 8. Rejected: a local companion service

Considered: a small local service the extension talks to, letting it write
directly to any project directory and removing the inbox entirely.

**Rejected** for this design, because it requires a listening socket, an
authentication scheme to stop arbitrary web pages writing files to disk, a second
process with its own lifecycle and failure modes, and network code in the
extension — a large amount of the least enjoyable kind of complexity for a
personal tool.

Session mode (§6.2) achieves most of the same outcome using the filesystem as the
communication channel: no socket, no authentication, no second protocol, and the
extension stays unchanged.

The trade is explicitness. A companion service could show the destination in the
browser, where the user is actually looking; session mode's armed state is
invisible there. That is a real cost, mitigated rather than eliminated.

**Revisit if** real use shows the lack of in-browser feedback is the dominant
friction. The filing logic is shared either way, so this remains an additive
change rather than a rewrite.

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
