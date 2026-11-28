// Runs inside the page, injected on demand when the popup opens.
//
// The point of the extension is not the download: it is this function. A
// publisher's page carries structured citation markup that does not exist
// anywhere inside the PDF, so reading it here produces better metadata than any
// amount of parsing the document later.
//
// Everything below is a standard emitted in the same shape by nearly every
// academic publisher. There are no site-specific rules, and there should not
// be: work that scales with the number of websites is a maintenance treadmill.
(() => {
  const metas = (name) =>
    [...document.querySelectorAll(`meta[name="${name}"], meta[property="${name}"]`)]
      .map((m) => (m.content || "").trim())
      .filter(Boolean);

  const meta = (name) => metas(name)[0] || "";

  // Google Scholar's citation_* tags: the de facto standard.
  const out = {
    url: location.href,
    title: meta("citation_title") || meta("og:title") || document.title,
    authors: metas("citation_author"),
    doi: meta("citation_doi"),
    journal: meta("citation_journal_title") || meta("citation_conference_title"),
    date: meta("citation_publication_date") || meta("citation_date"),
    pdf_url: meta("citation_pdf_url"),
    abstract: meta("citation_abstract") || meta("og:description") || meta("description"),
  };

  // JSON-LD, where a publisher provides it instead of or alongside the above.
  if (!out.doi || !out.authors.length) {
    for (const node of document.querySelectorAll('script[type="application/ld+json"]')) {
      try {
        const data = JSON.parse(node.textContent);
        for (const item of [].concat(data, data["@graph"] || [])) {
          if (!item || typeof item !== "object") continue;
          if (!out.title && item.headline) out.title = item.headline;
          if (!out.doi && item.doi) out.doi = item.doi;
          if (!out.abstract && item.abstract) out.abstract = item.abstract;
          if (!out.authors.length && item.author) {
            out.authors = [].concat(item.author).map((a) => a.name || a).filter(Boolean);
          }
        }
      } catch {
        // Malformed JSON-LD is common; it is not worth failing a capture over.
      }
    }
  }

  // arXiv identifiers, from the page or from the address bar.
  const arxiv = (location.href + " " + (out.doi || "")).match(/arxiv\.org\/(?:abs|pdf)\/(\d{4}\.\d{4,5})|arXiv[:.](\d{4}\.\d{4,5})/i);
  out.arxiv_id = arxiv ? arxiv[1] || arxiv[2] : "";
  if (out.arxiv_id && !out.pdf_url) out.pdf_url = `https://arxiv.org/pdf/${out.arxiv_id}`;

  // A DOI printed in the page body, when no tag carries it.
  if (!out.doi) {
    const m = document.body.innerText.match(/\b10\.\d{4,9}\/[-._;()/:A-Za-z0-9]+/);
    if (m) out.doi = m[0].replace(/[.,;:)\]]+$/, "");
  }

  // Last resort for the file itself: a link on the page that looks like a PDF.
  if (!out.pdf_url) {
    const link = [...document.querySelectorAll("a[href]")].find((a) =>
      /\.pdf($|\?)|\/pdf\//i.test(a.href)
    );
    if (link) out.pdf_url = link.href;
  }
  if (!out.pdf_url && location.pathname.toLowerCase().endsWith(".pdf")) {
    out.pdf_url = location.href;
  }

  out.abstract = (out.abstract || "").replace(/\s+/g, " ").trim();
  return out;
})();
