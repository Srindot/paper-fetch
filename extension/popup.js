// The popup asks exactly one question: which tags.
//
// It never asks where the paper should go. That decision is usually not
// knowable while you are still reading, and forcing it here is friction at the
// worst moment. The destination is chosen later, by running the command inside
// the project you are filing into.
//
// Everything here is built for speed: the field is focused on open, Enter
// saves, Escape closes, and digits 1-9 toggle your most-used tags without
// touching the mouse.

const $ = (id) => document.getElementById(id);

let meta = null;
let chips = [];

async function init() {
  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });

  // Draw the tag controls before the page read finishes: they do not depend on
  // it, and the field should be ready to type into immediately.
  renderChips(await FP.knownTags(), await FP.lastTags());
  $("tags").focus();

  try {
    meta = await FP.read(tab.id);
  } catch (e) {
    show("Cannot read this page", String(e.message || e), true);
    return;
  }

  $("title").textContent = meta.title || tab.title || "Untitled";

  const bits = [];
  if (meta.authors?.length) {
    bits.push(esc(meta.authors[0]) + (meta.authors.length > 1 ? " et al." : ""));
  }
  if (meta.journal) bits.push(esc(meta.journal));
  if (meta.arxiv_id) bits.push(`<span class="id">arXiv:${esc(meta.arxiv_id)}</span>`);
  else if (meta.doi) bits.push(`<span class="id">${esc(meta.doi)}</span>`);
  if (!meta.pdf_url) bits.push(`<span class="warn">no PDF found on this page</span>`);

  $("sub").innerHTML = bits.join(" &middot; ");
  $("save").disabled = !meta.pdf_url;
}

function show(title, sub, isError) {
  $("title").textContent = title;
  $("sub").textContent = sub || "";
  if (isError) $("status").className = "err";
}

const esc = (s) =>
  String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));

// Offering previously used tags as one-key toggles is faster than typing and
// keeps the vocabulary consistent.
function renderChips(known, last) {
  const box = $("recent");
  box.innerHTML = "";
  chips = [];

  known.slice(0, 9).forEach((tag, i) => {
    const b = document.createElement("button");
    b.className = "chip";
    b.innerHTML = `${esc(tag)}<span class="key">${i + 1}</span>`;
    b.tabIndex = -1;
    b.onclick = (ev) => {
      ev.preventDefault();
      toggle(tag);
      $("tags").focus();
    };
    box.append(b);
    chips.push({ tag, el: b });
  });

  // Pre-select the tags used last time: during a reading session, consecutive
  // captures usually belong together.
  if (last.length) {
    $("tags").value = last.join(", ");
    syncChips();
  }
}

function currentTags() {
  return FP.parseTags($("tags").value);
}

function setTags(tags) {
  $("tags").value = tags.join(", ");
  syncChips();
}

function toggle(tag) {
  const cur = currentTags();
  setTags(cur.includes(tag) ? cur.filter((t) => t !== tag) : [...cur, tag]);
}

function syncChips() {
  const cur = currentTags();
  for (const { tag, el } of chips) el.classList.toggle("on", cur.includes(tag));
}

async function save() {
  if ($("save").disabled) return;
  $("save").disabled = true;
  $("status").className = "";
  $("status").textContent = "Saving…";

  try {
    await FP.save(meta, currentTags());
    $("status").className = "ok";
    $("status").textContent = "Saved — file it with: fetchpaper add";
    setTimeout(() => window.close(), 900);
  } catch (e) {
    $("status").className = "err";
    $("status").textContent = String(e.message || e);
    $("save").disabled = false;
  }
}

$("save").onclick = save;
$("tags").addEventListener("input", syncChips);

document.addEventListener("keydown", (e) => {
  if (e.key === "Escape") {
    window.close();
    return;
  }
  if (e.key === "Enter") {
    e.preventDefault();
    save();
    return;
  }
  // Digits toggle a chip, but only with a modifier, so numbers can still be
  // typed into a tag name.
  if ((e.altKey || e.ctrlKey) && /^[1-9]$/.test(e.key)) {
    const c = chips[Number(e.key) - 1];
    if (c) {
      e.preventDefault();
      toggle(c.tag);
    }
  }
});

init();
