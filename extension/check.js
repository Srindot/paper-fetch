// Self-check for the extension's pure logic, runnable without a browser.
//
//     gjs extension/check.js          (gjs, from gjs-console)
//
// It parses every source file to catch syntax errors, then exercises the
// functions that decide filenames and tags — the ones the Go side depends on
// agreeing with. Anything touching chrome.* or the DOM needs a real browser
// and is not covered here.

const GLib = imports.gi.GLib;

function read(path) {
    const [, bytes] = GLib.file_get_contents(path);
    return imports.byteArray.toString(bytes);
}

const dir = 'extension';
let failures = 0;

function fail(msg) {
    failures++;
    print('  FAIL  ' + msg);
}

function pass(msg) {
    print('  ok    ' + msg);
}

// 1. Every file must at least compile.
for (const f of ['capture.js', 'popup.js', 'background.js', 'extract.js']) {
    try {
        new Function(read(`${dir}/${f}`));
        pass(`parses: ${f}`);
    } catch (e) {
        fail(`syntax in ${f}: ${e.message}`);
    }
}

// 2. The naming and tag rules the CLI relies on.
const FP = new Function(read(`${dir}/capture.js`) + '; return FP;')();

function eq(name, got, want) {
    if (got === want) pass(name);
    else fail(`${name}: got ${JSON.stringify(got)}, want ${JSON.stringify(want)}`);
}

eq('slug transliterates', FP.slug('Müller & Co.'), 'Muller_Co');
eq('slug of an arXiv id', FP.slug('2006.11239'), '2006_11239');
eq('slug never empty', FP.slug(''), 'paper');
eq('slug is bounded', FP.slug('x'.repeat(200)).length <= 60, true);

eq('tag lowercased', FP.normalizeTag('  Computer Vision '), 'computer-vision');
eq('tag hash stripped', FP.normalizeTag('#CV'), 'cv');
eq('tags deduped', JSON.stringify(FP.parseTags('cv, CV , robotics,')), '["cv","robotics"]');

// 3. The sidecar must carry every field the Go side reads.
const sidecar = FP.sidecarFrom(
    { url: 'u', title: 't', authors: ['A B'], doi: 'd', arxiv_id: 'a', abstract: 'x', journal: 'j', date: '2017-06-12' },
    ['tag']
);
for (const k of ['url', 'title', 'authors', 'doi', 'arxiv_id', 'abstract', 'journal', 'date', 'tags', 'captured_at']) {
    if (!(k in sidecar)) fail(`sidecar is missing ${k}`);
}
if (!failures) pass('sidecar carries every field the CLI reads');

print(failures ? `\n${failures} check(s) failed` : '\nall extension checks passed');
if (failures) imports.system.exit(1);
