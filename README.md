# Paper Fetch

A reference manager that lives in your terminal and keeps papers next to the
work that cites them.

![fetchpaper](docs/screenshot.svg)

Save a paper from your browser with the Zotero Connector and it shows up in
fetchpaper: PDF, full text, BibTeX and your tags, as plain files. No database,
no account.

- **Browse** your library, projects and tags in a yazi-style browser. Papers
  open in Okular, and it remembers the page where you stopped.
- **Explore** citation trees, an author's other papers, and researchers with
  their h-index, all from [OpenAlex](https://openalex.org).
- **Keep up** with a daily arXiv digest, sorted under your own tags.
- **Share** a project through git: clone someone's and their papers join your
  library.
- **Ask your AI.** `fetchpaper mcp` gives Claude your library and your exact
  BibTeX keys.

## Install

```bash
sudo apt install poppler-utils           # or: dnf install poppler-utils / pacman -S poppler
git clone https://github.com/Srindot/paper-fetch && cd paper-fetch
make install                             # needs Go 1.26+; installs to ~/.local/bin
fetchpaper service install               # starts when your browser saves a paper
```

Then add the **Zotero Connector** extension to your browser. You don't need
Zotero itself.

## Use

```bash
fetchpaper                                         # open the browser
cd ~/thesis/ch3 && fetchpaper add 'world models'   # put a paper on this project's shelf
fetchpaper digest                                  # today's arXiv, ranked for you
```

In the browser, the bottom line always shows what you can press. The ones
worth knowing:

| key | does |
|---|---|
| `o` | open in Okular |
| `y` | copy cite key, BibTeX, reference… |
| `t` | tags |
| `c` · `w` | citation tree · the authors' papers |
| `s` · `/` | search everything · filter this list |
| `S` | search all published papers and researchers |
| `gd` | the daily digest |
| `?` | every key |

More: [how papers are stored](docs/STORAGE.md) ·
[the browser extension protocol](docs/CONNECTOR.md).

MIT licensed.
