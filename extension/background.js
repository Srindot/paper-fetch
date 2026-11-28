// The quick-save path: one keystroke, no popup, your previous tags reused.
//
// Most captures during a reading session share the same tags, so re-typing them
// is pure friction. Alt+Shift+S saves immediately; Alt+S opens the popup when
// the tags need to change.
importScripts("capture.js");

chrome.commands.onCommand.addListener(async (command) => {
  if (command !== "quick-save") return;

  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true });
  if (!tab?.id) return;

  try {
    const meta = await FP.read(tab.id);
    const tags = await FP.lastTags();
    await FP.save(meta, tags);
    notify("Saved to inbox", meta.title || "", tags);
  } catch (e) {
    notify("Could not capture", String(e.message || e));
  }
});

function notify(title, message, tags) {
  const body = tags?.length ? `${message}\n#${tags.join(" #")}` : message;
  chrome.notifications.create({
    type: "basic",
    iconUrl: "icon128.png",
    title,
    message: body.slice(0, 180) || " ",
  });
}
