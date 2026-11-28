# Legacy shell implementation

The original Bash and PowerShell versions, kept for reference.

They are superseded by the Go command in `cmd/fetchpaper`, which replaces both
with one binary that cross-compiles to Linux, macOS and Windows. Keeping two
implementations of the same logic meant every fix had to be made twice, and in
practice one of them always drifted.

Known problems in these scripts, all of which the rewrite addresses:

- **Abstract extraction** matched `^Abstract` at the start of a line, discarded
  the first line of what it found, and took a fixed 20-line window with no
  terminator. It also never asked Crossref for an abstract.
- **Author names** were joined into one string and split again later. Non-ASCII
  letters were deleted rather than transliterated, turning `Müller` into
  `Mller`, and the surname was taken as the last whitespace-separated word, so
  `van der Berg` became `Berg`.
- **BibTeX** was assembled by hand: always `@article`, never a journal, volume,
  pages or publisher, with no LaTeX escaping and no brace protection for
  capitalisation.
- **The arXiv identifier** was matched anywhere in any URL, so an unrelated link
  containing `2023.12345` was sent to the arXiv API.
- `rm "$INPUT"` deleted the user's original file by default.
- `mkdir temp/` and `rm -rf temp/` ran in the working directory, destroying any
  directory called `temp` that was already there.
