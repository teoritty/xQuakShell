// frontend/src/lib/fileTree/wiring.test.ts
//
// The modules in this directory are only worth having if both panes actually
// use them. Extracting shared logic and leaving one pane on its own private
// copy is strictly worse than not extracting it: the copy still drifts, and now
// there is a passing test suite next to it suggesting otherwise.
//
// There is no component test infrastructure in this repo — no vitest, no jsdom —
// so this reads the source, the way paneSelection.test.ts and
// discoveryMarkup.test.ts already do.

import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error('FAIL: ' + msg);
}

const LIB = dirname(dirname(fileURLToPath(import.meta.url)));
const PANES = ['FileTree.svelte', 'LocalFileTree.svelte'];
const source = new Map(PANES.map((p) => [p, readFileSync(join(LIB, p), 'utf8')]));

// --- both panes are wired to the shared modules ---
for (const pane of PANES) {
  const src = source.get(pane)!;
  assert(/from '\.\/fileTree\/sorting'/.test(src), `${pane} sorts through fileTree/sorting`);
  assert(/from '\.\/fileTree\/selection'/.test(src), `${pane} selects through fileTree/selection`);
  assert(/from '\.\/fileTree\/paths'/.test(src), `${pane} derives paths through fileTree/paths`);
  assert(/from '\.\/fileTree\/dragPayload'/.test(src), `${pane} reads drags through fileTree/dragPayload`);
  assert(/from '\.\/fileTree\/uniqueName'/.test(src), `${pane} names new entries through fileTree/uniqueName`);
  assert(/from '\.\/fileTree\/deletePrompt'/.test(src), `${pane} words its delete prompt through fileTree/deletePrompt`);
  assert(/from '\.\/fileTree\/columnPrefs'/.test(src), `${pane} persists columns through fileTree/columnPrefs`);
  assert(/from '\.\/fileTree\/FilePaneHeader\.svelte'/.test(src), `${pane} renders the shared header`);
  assert(/import '\.\/fileTree\/fileTreeShared\.css'/.test(src), `${pane} takes its styles from the shared sheet`);
  assert(!/<style>/.test(src), `${pane} must not grow a private style block back`);
}

// --- and no pane keeps a private copy of what it now imports ---
// Each name below was defined identically in both panes before the extraction.
const MUST_NOT_REDEFINE = [
  'formatSize',
  'parseTimestamp',
  'compareValues',
  'sortValue',
  'applySort',
  'reapplySortToTree',
  'findNode',
  'uniqueName',
  'isAtFilesystemRoot',
  'parentDirectory',
  'normalizePathInput',
  'describeDelete',
  'readDragPayload',
  'saveColumnPrefs',
];
for (const pane of PANES) {
  const src = source.get(pane)!;
  for (const name of MUST_NOT_REDEFINE) {
    assert(!new RegExp(`function\\s+${name}\\s*\\(`).test(src), `${pane} must not redefine ${name}`);
  }
}

// --- the selection algebra in particular is gone, not just renamed ---
// This is the shape that indexed the listing without checking the result and
// dereferenced nodes[-1] on a shift-click outside the current directory.
for (const pane of PANES) {
  const src = source.get(pane)!;
  assert(!src.includes('next.add(nodes[i].path)'), `${pane} must not walk a range itself`);
  assert(!/lastSelectedPath\s*!=\s*null\s*\?\s*nodes\.findIndex/.test(src), `${pane} must not resolve the anchor itself`);
}

// --- the delete prompt is computed, not spelled out in the markup ---
for (const pane of PANES) {
  const src = source.get(pane)!;
  assert(src.includes('deletePrompt.requireCheckbox'), `${pane} takes its checkbox rule from describeDelete`);
  assert(!src.includes("'Delete items?'"), `${pane} must not inline the delete copy`);
  assert(!src.includes('This action cannot be undone'), `${pane} must not inline the delete warning`);
}

// --- the path input belongs to the header, not the panes ---
for (const pane of PANES) {
  const src = source.get(pane)!;
  assert(!src.includes('pathInputEl'), `${pane} must not track the path input element itself`);
  assert(!src.includes('class="path-bar"'), `${pane} must not render its own path bar`);
}

// --- a pane moves only after the directory it moves to has been listed ---
// Setting currentPath first and listing second is what left a pane showing a folder the user could
// not read, with an empty listing under it. Every move goes through fileTree/enterDir.
for (const pane of PANES) {
  const src = source.get(pane)!;
  assert(/from '\.\/fileTree\/enterDir'/.test(src), `${pane} enters directories through fileTree/enterDir`);
  assert(!/currentPath = (path|parent|nextPath);/.test(src), `${pane} must not move to a directory before listing it`);
}

// --- a pane's path travels with the tab ---
// SessionView registers the snapshot sources and binds to currentPath, so both panes must export
// it; a pane that keeps its path private reopens on home every time the tab crosses a window
// border. The remote pane also takes its staged path itself, because only it knows when the
// session's readiness latch fires and what fallback that latch carries; the local pane has no
// latch, so SessionView hands the staged path in through the binding.
for (const pane of PANES) {
  assert(/export let currentPath/.test(source.get(pane)!), `${pane} exports its path so the tab snapshot can capture it`);
}
assert(/takeStagedPath\(sessionId, 'remotePane'/.test(source.get('FileTree.svelte')!),
  'FileTree opens at the path its moved tab carried, not only at the latch path');
assert(/if \(!currentPath\)/.test(source.get('LocalFileTree.svelte')!),
  'LocalFileTree keeps the path a moved tab carried in instead of always starting at home');
const view = readFileSync(join(LIB, 'SessionView.svelte'), 'utf8');
assert(/registerSnapshotSource\(session\.sessionId, 'remotePane'/.test(view), 'SessionView publishes the remote pane path with the tab');
assert(/registerSnapshotSource\(session\.sessionId, 'localPane'/.test(view), 'SessionView publishes the local pane path with the tab');
assert(/bind:currentPath=\{remotePanePath\}/.test(view), 'SessionView reads the remote path back through the binding');
assert(/bind:currentPath=\{localPanePath\}/.test(view), 'and seeds the local pane back through it');

// --- the panes stay symmetric ---
// They are near-clones by design (remote over SFTP, local over the host FS).
// Whatever one of them learns to import from here, the other one should too.
const importsOf = (src: string) =>
  [...src.matchAll(/from '\.\/fileTree\/([\w.]+)'/g)].map((m) => m[1]).sort().join(',');
assert(
  importsOf(source.get('FileTree.svelte')!) === importsOf(source.get('LocalFileTree.svelte')!),
  'both panes must import the same set of fileTree modules, or the split has drifted',
);

console.log('OK fileTree/wiring');
