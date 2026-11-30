# Connector architecture

Status: built and in use. Supersedes the hand-written resolver strategy in
ARCHITECTURE.md §7.

## Why

Three of the four complaints that stopped this tool being used share one cause,
and it is not storage:

| symptom | cause |
|---|---|
| papers filed as `Untitled` | no metadata for sites we have no resolver for |
| "doesn't extract the pdf at all" | publisher pages need cookies and a real session |
| no usable BibTeX | downstream of the first — no identifier, no authority entry |

All three are **acquisition** failures. The library model, the plain files and
the project layout were never the problem.

Acquisition is also the part we are worst placed to solve. Writing one site
resolver per session does not converge: there are thousands of publishers, and
the ones that matter most are the ones that fight automated clients hardest.
Zotero already solved this, with ~760 community-maintained translators and a
browser extension that runs them against the live DOM with the user's own
session.

So: stop writing resolvers. Take Zotero's acquisition layer and keep our own
storage layer.

## Vocabulary

Three pieces, with the names we use throughout:

| name | what it is | who writes it |
|---|---|---|
| **extractor** | the Zotero Connector browser extension, unmodified | Zotero |
| **connector** | an HTTP layer *inside our binary* speaking Zotero's local protocol | us |
| **package** | the Go tool: storage, search, export, notes, contents.md | us |

The extractor both translates *and* downloads the PDF, because both need the
live page. Translation cannot move out of the browser: translators operate on
the DOM, which is why `/connector/savePage` requires `html` and not just a URL.
Anything outside the browser has to re-fetch the page, and gets blocked.

The connector is a protocol surface, not a separate program.

## What we get, what we build, what we delete

**From Zotero, for free, maintained by them**

- ~760 site translators, fetched live from `repo.zotero.org`
- the translation framework
- in-browser PDF download with the user's institutional access
- the extractor's UI and its updates

**We build** — all Go, all inside the package

1. an HTTP server on `127.0.0.1:23119` routing `/connector/<method>`
2. four real endpoints (below)
3. Zotero item JSON → `info.yaml`
4. project directories exposed as Zotero "collections"

**We delete**

- our own browser extension (`extension/`, sidecars)
- the NTRS resolver and the site-identifier layer
- probably the inbox and the picker: the destination is chosen in the browser,
  at the moment you are looking at the paper, which is the moment you know

The CLI path (`fetchpaper add <url>`, arXiv + Crossref) stays, for when there is
no browser in the loop.

## Protocol

Base URL, from `zotero-connectors/src/common/zotero.js`:

    "connector.url": 'http://127.0.0.1:23119/'

Requests arrive as `POST /connector/<method>` with
`X-Zotero-Connector-API-Version: 3`.

**Authentication is one response header.** The extractor decides whether it is
talking to a real client by looking for `X-Zotero-Version` on the response; if
it is absent it treats the reply as a connection failure. We set it on
everything.

### Endpoints

Twenty exist. Our treatment of each:

| treatment | endpoints |
|---|---|
| **implement** | `ping`, `getSelectedCollection`, `saveItems`, `saveAttachment`, `updateSession` |
| **decline deliberately** | `getTranslators`, `getTranslatorCode` |
| **stub** | `hasAttachmentResolvers` (false), `delaySync`, `sendToBack`, `getClientHostnames` |
| **not implemented, loudly** | `detect`, `request`, `proxies`, `installStyle`, `import`, `selectItems`, `saveSnapshot`, `saveSingleFile`, `saveAttachmentFromResolver`, `saveStandaloneAttachment`, `getRecognizedItem` |

Declining the two translator endpoints is a feature, not a gap. Both call sites
fall back to `repo.zotero.org` when the client errors, so the extractor fetches
translators itself — live-updating, and nothing for us to vendor or keep in
sync.

`request` is deliberately never implemented: it would make our listener fetch
arbitrary URLs on behalf of a web page.

### The save sequence

1. `POST /connector/saveItems` — translated metadata; opens a **session**,
   identified by `sessionID`
2. `POST /connector/saveAttachment` — the PDF as **raw body bytes**, with an
   `X-Metadata` JSON header carrying `sessionID`, `parentItemID` and `url`
3. `POST /connector/updateSession` — tags, note and destination, sent when the
   user edits them in the extractor's save popup. Tags arrive as an array on
   recent connectors and as a comma-delimited string on older ones; accept both.

   The popup stays open after the PDF lands, and that is when most people
   type tags, so `updateSession` keeps working after the paper is filed: the
   session lives on for ten minutes and each update is applied to the paper
   on disk — the tag change applied, a newly picked project attached (and
   an unpicked one detached), the note written into `notes.md` while it
   still holds only what the browser put there. Each update is applied as a
   change against the previous one (tags added, tags removed), never as a
   wholesale replacement, so tags the paper already had — saved before, or
   added with `t` — survive. Closing the session at filing time, as the first
   version did, answered every late edit with `SESSION_NOT_FOUND` and lost
   the tags.

   The translator's own tags on an item (IEEE index terms, arXiv subject
   classes) are not tags in our sense: they are stored as `keywords` in
   `info.yaml`, and the user's tags are only what was typed. Zotero keeps
   them as "automatic" tags beside the manual ones; mixed into one list they
   buried the few tags actually chosen.

   `getSelectedCollection` offers existing tags for the popup's autocomplete
   as `{"L1": [{"tag": "…", "type": 0}, …]}`, the shape `Zotero.Tags.getAll`
   returns. The popup reads `item.tag`; bare strings autocomplete nothing.

Errors are named: `METADATA_NOT_PROVIDED`, `SESSION_ID_NOT_PROVIDED`,
`SESSION_NOT_FOUND`.

### No document, no save

A paper with no PDF is a failed save, not a partial one. If `saveAttachment`
never arrives, or arrives empty, the session is discarded and nothing is
written: no `info.yaml`, no directory, no index entry.

This is deliberate. Metadata without the document is exactly the state that
made the previous design feel broken — a green tick over an empty folder. A
reference manager that cannot produce the paper has not done its job.

The extractor already reports this where you are: `ProgressWindow.jsx` renders
a `progressWindow_downloadFailed` message in the browser when an attachment
fails, so the failure is visible at the moment it happens and we need invent no
notification channel of our own.

Recovery is the path that already works — download by hand, then
`fetchpaper add ~/Downloads/paper.pdf`.

Accepted consequence: there is no way to record a work held only on paper, or
one awaited from inter-library loan. If that becomes a real need it is a flag,
not a redesign.

## Working rule on licensing

Zotero's source is AGPL-3.0; this repo is MIT. The distinction we hold to:

- **match the wire** — paths, methods, headers, JSON field names, error strings,
  status codes, sequence. These are facts about the protocol and cannot be
  avoided while remaining compatible.
- **write our own code** — no transliteration of their JavaScript. If
  compatibility did not demand it, our code should not resemble theirs.

Prefer `server_connectorTest.js` over `server_connector.js` as the reference:
tests describe observable behaviour, which is the part we must match, and say
nothing about internal structure, which is the part we must not copy.

Their source lives in `resources/`, which is gitignored. It is never committed.

## Running

The extractor polls `127.0.0.1:23119` to decide whether a client exists, so
something must answer at the moment of a save. That something need not be a
process we keep alive.

**systemd socket activation.** systemd holds the port itself — no process, no
memory — and starts `fetchpaper serve` only when a connection arrives. The
server exits after a few minutes idle. Wake on capture, sleep afterwards,
nothing resident in between.

    fetchpaper.socket    ListenStream=127.0.0.1:23119
    fetchpaper.service   ExecStart=fetchpaper serve

`fetchpaper serve` also runs standalone in the foreground: the fallback
anywhere without systemd, and the way to watch traffic while developing.

`fetchpaper status` reports whether the listener is reachable and which
extractor version last spoke to it.

**Port collision.** A real Zotero install owns 23119. Detect at startup and say
so plainly, rather than failing to bind in silence.

## The listener is a write endpoint

It accepts data from a browser and writes files to disk, so it treats its input
as hostile:

- bind `127.0.0.1` only, never `0.0.0.0`
- require `X-Zotero-Connector-API-Version` on every request
- check `Origin` and reject what the extractor would not send
- never implement `request` — it would let a page use us to fetch arbitrary
  URLs on its behalf
- cap body size on `saveAttachment`

Any page you visit can issue requests to localhost. None of this is expensive,
and all of it is easier now than retrofitted later.

## Risks

**The protocol is private and can drift.** This is the real long-term cost.
The mitigation is a conformance suite: port the cases in
`server_connectorTest.js` into Go table tests, so a connector update that
breaks us fails a test rather than silently dropping papers. Pin a known-good
extractor version in the README and have `cleanup` report the installed one.

**Failures must be loud.** The previous design disguised download failures as
successes, and that is most of why the tool stopped being used. Every
unimplemented method returns a named error naming the method.

## Stages — all done

1. `ping` + `getSelectedCollection` + version header — the extractor shows us
   as available, and its destination picker lists real project directories
   alongside "library only"
2. `saveItems` + `saveAttachment` → a complete entry in the library, or a
   rejected save
3. `updateSession` → tags and note
4. conformance tests ported from Zotero's suite
5. socket activation, port-collision detection, listener hardening
6. delete our extension, the NTRS resolver and the site-identifier layer
