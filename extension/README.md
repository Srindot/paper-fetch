# fetchpaper browser extension

One keystroke saves a paper's PDF and its citation metadata into your inbox.

Styled with [Rosé Pine](https://rosepinetheme.com) — Dawn in light mode, Main in
dark, following your system setting.

## Install

1. Open `chrome://extensions` (or `edge://extensions`)
2. Turn on **Developer mode**
3. **Load unpacked** → select this directory

Chrome can only write inside its download directory, which is why the inbox is
`~/Downloads/paper-inbox`.

## Two ways to capture

| | Shortcut | What happens |
|---|---|---|
| **Quick save** | `Alt+Shift+S` | saves instantly, reusing your last tags. No popup. |
| **Capture with tags** | `Alt+S` | opens the popup to change tags first |

Quick save exists because consecutive captures in a reading session almost
always share the same tags, and retyping them is pure friction. Rebind both in
`chrome://extensions/shortcuts`.

### In the popup

Built so your hands never leave the keyboard:

- the tag field is **focused on open**
- **`Enter`** saves · **`Esc`** closes
- **`Alt+1` … `Alt+9`** toggle your nine most-used tags
- your previous tags are **pre-filled**, so repeat captures are one keystroke
- used tags are offered as chips and as autocomplete

Tags are normalised on entry, so `Computer Vision`, `computer-vision` and `#CV `
cannot become three different tags.

## What it saves

For a capture of `2006.11239`:

```
~/Downloads/paper-inbox/
├── 2006_11239.pdf
└── 2006_11239.json
```

The two share a basename; that is how `fetchpaper` pairs them. The JSON holds
what the *page* knew and the PDF does not: citation metadata, the source URL,
the abstract, and your tags.

## Why metadata is read here

Nearly every academic publisher emits Google Scholar's `citation_*` meta tags in
the same shape — title, authors in order, DOI, PDF link. That is a standard, not
a per-site scraper, so one parser covers IEEE, Springer, ACM, Elsevier, Nature
and the rest with nothing to maintain when a site is redesigned.

`extract.js` also falls back to JSON-LD, to an arXiv identifier in the address
bar, and to a DOI printed in the page body. There are deliberately **no**
site-specific rules: work that scales with the number of websites is a treadmill
that eventually stops being worth walking.

Being signed in is the other half. Paywalled and bot-blocked downloads work
because the request comes from your own authenticated session.

## Why it only asks for tags

Tags are knowable in a second while you are reading. Which project a paper
belongs to usually is not. Asking the easy question now and deferring the hard
one is what keeps capture to one keystroke.

## Then

```bash
cd ~/thesis/ch3
fetchpaper add
```

## Files

| | |
|---|---|
| `manifest.json` | permissions, shortcuts |
| `extract.js` | injected into the page; reads citation metadata |
| `capture.js` | shared logic: filenames, tags, sidecar, downloads |
| `popup.js` / `popup.html` | the keyboard-first popup |
| `background.js` | the quick-save shortcut |
| `theme.css` | Rosé Pine variables |
| `check.js` | `make test-extension` — syntax and logic, no browser needed |

`capture.js` is shared by the popup and the shortcut on purpose: a quick save
and a deliberate save must produce identical files, or the two paths drift and
only one of them stays correct.
