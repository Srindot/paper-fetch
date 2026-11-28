// Shared capture logic, used by the popup and by the quick-save shortcut.
//
// It is plain functions over a metadata object so that both entry points behave
// identically: a quick save and a deliberate save must produce the same files,
// or the two paths drift and only one of them stays correct.

const FP = {
  slug(s) {
    return (
      (s || "")
        .normalize("NFD")
        .replace(/[̀-ͯ]/g, "")
        .replace(/[^A-Za-z0-9]+/g, "_")
        .replace(/^_+|_+$/g, "")
        .slice(0, 60) || "paper"
    );
  },

  // Tags are normalised here, at the point of entry, so that the vocabulary
  // cannot fragment into "CV", "cv" and "computer vision".
  normalizeTag(t) {
    return t.trim().toLowerCase().replace(/^#/, "").replace(/\s+/g, "-");
  },

  parseTags(s) {
    return [...new Set((s || "").split(",").map(FP.normalizeTag).filter(Boolean))];
  },

  sidecarFrom(meta, tags) {
    return {
      url: meta.url,
      title: meta.title,
      authors: meta.authors || [],
      doi: meta.doi || "",
      arxiv_id: meta.arxiv_id || "",
      abstract: meta.abstract || "",
      journal: meta.journal || "",
      date: meta.date || "",
      tags,
      captured_at: new Date().toISOString(),
    };
  },

  // A browser extension may only write inside the download directory, which is
  // why the inbox lives there rather than anywhere more convenient.
  download(url, filename) {
    return new Promise((resolve, reject) => {
      chrome.downloads.download({ url, filename, conflictAction: "uniquify" }, (id) => {
        if (chrome.runtime.lastError) reject(new Error(chrome.runtime.lastError.message));
        else resolve(id);
      });
    });
  },

  async save(meta, tags) {
    if (!meta || !meta.pdf_url) throw new Error("no PDF found on this page");

    const base = FP.slug(meta.arxiv_id || meta.doi || meta.title);
    const sidecar = FP.sidecarFrom(meta, tags);

    // The PDF and its sidecar share a basename; that is how the command-line
    // tool pairs them without the two sides agreeing on an identifier.
    await FP.download(meta.pdf_url, `paper-inbox/${base}.pdf`);
    await FP.download(
      "data:application/json;charset=utf-8," +
        encodeURIComponent(JSON.stringify(sidecar, null, 2)),
      `paper-inbox/${base}.json`
    );

    await FP.remember(tags);
    return base;
  },

  async remember(tags) {
    const { tags: known = [] } = await chrome.storage.local.get("tags");
    // Most recently used first, so the chips stay relevant over time.
    const merged = [...new Set([...tags, ...known])].slice(0, 40);
    await chrome.storage.local.set({ tags: merged, lastTags: tags });
  },

  async lastTags() {
    const { lastTags = [] } = await chrome.storage.local.get("lastTags");
    return lastTags;
  },

  async knownTags() {
    const { tags = [] } = await chrome.storage.local.get("tags");
    return tags;
  },

  // Injects the page reader and returns what it found.
  async read(tabId) {
    const [{ result }] = await chrome.scripting.executeScript({
      target: { tabId },
      files: ["extract.js"],
    });
    return result;
  },
};

if (typeof module !== "undefined") module.exports = FP;
