// Source-scanning guards for the AI panel, in the spirit of architecture.test.ts and
// discoveryMarkup.test.ts - two invariants that a reviewer cannot keep noticing by hand.
//
// First, and the reason this file exists: every string the panel prints - the model's answer, a
// tool's arguments, a tool's output - arrives from outside the application. A model that repeats
// markup it read from a remote file is still repeating markup. Interpolation escapes it; `{@html}`
// would not, and there is no path in this feature where raw HTML is what we want to draw.
//
// Second, the right column of a session: exactly one of the file browser and the AI panel, and
// both ride the tile's collapse flag - the header button is a switch for the whole right ear, and
// a chat that ignored the flag would leave that click with nothing to hide. The flag stays the
// user's own: SessionView itself never writes it, and a chat arriving at a collapsed ear borrows
// the un-collapse and returns it when it leaves, so closing the panel leaves them looking at
// exactly the layout they set.
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

function assert(cond: boolean, msg: string): void {
  if (!cond) throw new Error(msg);
}

const HERE = dirname(fileURLToPath(import.meta.url));
const SRC = join(HERE, '..', '..');

function stripComments(src: string): string {
  let out = src;
  let previous: string;
  do {
    previous = out;
    out = out.replace(/<!--[\s\S]*?-->/g, '');
  } while (out !== previous);
  do {
    previous = out;
    out = out.replace(/\/\*[\s\S]*?\*\//g, '');
  } while (out !== previous);
  return out.replace(/(^|[^:])\/\/.*$/gm, '$1');
}

const panelFiles = readdirSync(HERE).filter((f) => f.endsWith('.svelte'));
assert(panelFiles.length > 0, 'the AI panel components are where this guard expects them');

for (const file of panelFiles) {
  const src = stripComments(readFileSync(join(HERE, file), 'utf8'));
  assert(!/\{@html\b/.test(src), `lib/ai/${file} renders markup with {@html}; model and tool text must only be interpolated`);
}

const sessionView = stripComments(readFileSync(join(SRC, 'lib', 'SessionView.svelte'), 'utf8'));
const aiAt = sessionView.indexOf('{@render aiColumn()}');
const filesAt = sessionView.indexOf('{#if !aiOpen && filesVisible}');
assert(/#snippet aiColumn\(\)/.test(sessionView), 'SessionView offers an AI column');
assert(filesAt > aiAt, 'the file column is the alternative to the AI column, never beside it');
assert(
  !/filesCollapsed\s*(=[^=]|\+\+|--)/.test(sessionView),
  'SessionView must never write filesCollapsed - the collapse flag belongs to the user'
);

// The full tool output outlives the first expansion of a panel only if the history is read again
// when a row it cannot answer for is opened. A "read once per mount" guard is invisible in the UI -
// the row just quietly falls back to the capped 240-rune summary - so the shape is pinned here.
const panel = stripComments(readFileSync(join(HERE, 'AIPanel.svelte'), 'utf8'));
const transcript = stripComments(readFileSync(join(HERE, 'ChatTranscript.svelte'), 'utf8'));
assert(
  /history\s*=\s*await\s+loadAIChatHistory\(chatId\)/.test(panel) && !/history\.length\s*[><=!]/.test(panel),
  'AIPanel re-reads the history on every expansion instead of caching one read per mount'
);
assert(
  /hasFullToolOutput\(history,\s*rows,\s*row\.seq\)/.test(transcript),
  'ChatTranscript asks for a read per row, on whether that row is covered - not on whether anything was read before'
);

// "New chat" is reachable from the header while the history view covers the transcript, and the
// body renders one or the other on `historyOpen` alone. A handler that mints the fresh id without
// closing the view changes state nobody can see - the click looks dead - so the close is pinned.
assert(
  /function onNewChat\(\)[^}]*historyOpen\s*=\s*false;/.test(panel),
  'AIPanel.onNewChat closes the history view: a new chat must replace it, not hide behind it'
);

// The window-less AI dock. Two invariants a reviewer cannot keep noticing by hand: the top-bar
// button exists exactly while no connection window does (a second door into the same chat next to
// the session one would be a contradiction), and the dock itself stays put when the first session
// arrives - a visibility flag that follows $sessions would yank an open conversation away the
// moment the user connects, which is the whole predictability requirement of this feature.
const app = stripComments(readFileSync(join(SRC, 'App.svelte'), 'utf8'));
const homeButton = stripComments(readFileSync(join(HERE, 'AIHomeButton.svelte'), 'utf8'));
const homeDock = stripComments(readFileSync(join(HERE, 'AIHomeDock.svelte'), 'utf8'));
assert(
  /\$:\s*available\s*=\s*\$sessions\.length === 0 && \$aiFeatureEnabled/.test(homeButton),
  'the top-bar AI chat button renders only while there is no connection window and the feature is on'
);
assert(
  /<AIHomeDock/.test(app) && /\{#if \$aiHomeOpen\}/.test(homeDock) && !/aiHomeOpen\.set\([^)]*\$sessions/.test(homeDock),
  'the open home dock survives the first connection - nothing in the layout closes it when a session appears'
);
// The dock is a column in the same content row whose other edges - the connection sidebar, a
// session's file column - all resize by dragging. A fixed-width pane beside them reads as a broken
// layout, and the handle's absence is invisible until someone tries to drag it.
assert(
  /on:mousedown=\{startResize\}/.test(homeDock) && /role="separator"/.test(homeDock),
  'the home dock carries a drag resizer with the separator role every other column edge has'
);

const tileGroup = stripComments(readFileSync(join(SRC, 'lib', 'tiles', 'TileGroup.svelte'), 'utf8'));
assert(/showAIToggle/.test(tileGroup), 'the tile header offers an AI button');
assert(
  /showAIToggle\s*=\s*!!activeSession\s*&&\s*\$aiFeatureEnabled/.test(tileGroup),
  'the AI button renders only for a session and only while the feature is on in settings'
);

// Handover: a session appearing while the home dock is open must open the AI column over the file
// browser (not a fresh chat) and give the panel a way back. The flag is a store now - SessionView
// writes it, the tile renders from it - so the pinned chain is store → SessionView → store read.
assert(
  /handoverAIHomeTo\(session\.sessionId\)/.test(sessionView) && /openAIPanelFor\(session\.sessionId\)/.test(sessionView),
  'a mounting session takes over the open home chat and opens the AI column through the store'
);
assert(
  /aiOpen=\{\$aiPanelOpenFor === tab\.session\.sessionId\}/.test(tileGroup),
  'the tile renders the AI column for exactly the session the store names'
);
assert(
  /filesToggle=\{showFilePanel\}/.test(sessionView) && /dispatch\('files'\)/.test(panel) && !/filesToggle/.test(homeDock),
  'the session AI panel offers the way back to the file manager; the home dock does not'
);

// An embed session (RDP and other connector desktops) has no terminal, so the chat column has to be
// rendered by its branch too: the assistant that just opened a connection for the user must not have
// its own answer replace the chat the user asked it in.
assert(
  /#snippet aiColumn\(\)/.test(sessionView) &&
    (sessionView.match(/\{@render aiColumn\(\)\}/g) || []).length === 2 &&
    /class="embed-area" style="flex: \{aiOpen && !filesCollapsed \? splitRatio : 100\}"[\s\S]{0,120}\{@render aiColumn\(\)\}/.test(sessionView),
  'the chat column is one snippet shared by the terminal and the embed body, and the embed body shrinks for it'
);
// The terminal branch has to yield to the AI column by the very ratio the drag sets. With the
// terminal pinned to flex:100 while the files column is hidden, the two grows no longer spell the
// dragged split: the panel follows the cursor at a fraction of its speed and cannot widen past
// about 40% of the row.
assert(
  /class="terminal-area" style="flex: \{\(filesVisible \|\| \(aiOpen && !filesCollapsed\)\) \? splitRatio : 100\}"/.test(sessionView),
  'the terminal column yields to either right-hand column, so the AI split keeps 1:1 with the handle'
);

// The header's collapse button is a switch for the whole right ear, chat included. The bug this
// pins: the AI column ignored the flag, so while a chat was open the button moved state nobody
// could see and the click looked dead. The chat rides the flag; the tile borrows the un-collapse
// only for the moment a chat needs to be seen on a collapsed ear, and hands it back on leave -
// that pair is what keeps the flag the user's own despite the borrow.
assert(
  /\{#if aiOpen && !filesCollapsed\}/.test(sessionView),
  'the AI column yields to the ear collapse - the header button hides and shows the chat with it'
);
assert(
  /on:click\|stopPropagation=\{\(\) => toggleTileFilePanel\(tile\.id\)\}/.test(tileGroup),
  'the tile header button stays the ear toggle, files and chat alike'
);
assert(
  /if \(collapsed\) setTileFilePanelCollapsed\(tile\.id, false\);/.test(tileGroup),
  'the AI button on a bound-but-hidden chat shows the ear again instead of closing a chat nobody sees'
);
assert(
  /title=\{aiChatVisible \? \$t\('ai\.panel\.hide'\) : \$t\('ai\.panel\.show'\)\}/.test(tileGroup),
  "the AI button names itself by whether the chat is visible, not merely bound - the other wording's click would look dead"
);
assert(
  /borrowEarForChat\(collapsed\)/.test(tileGroup) && /returnEarAfterChat\(earBorrowed\)/.test(tileGroup),
  'a chat landing on a collapsed ear borrows the un-collapse and hands it back: closing it restores the layout the user set'
);

// The in-field control. Send/stop must sit inside the same box as the textarea: a button parked
// beside the field reads as a different control mid-typing, and it is the field's own padding that
// keeps the text clear of the button. The standalone actions row is exactly what this replaced.
const composer = stripComments(readFileSync(join(HERE, 'ChatComposer.svelte'), 'utf8'));
assert(
  /class="field"[\s\S]*<textarea[\s\S]*<\/textarea>[\s\S]*<button[^>]*class="field-btn/.test(composer),
  'ChatComposer keeps the send/stop button inside the .field box that also holds the textarea'
);
assert(!/class="actions"/.test(composer), 'the separate actions row is gone - it placed the button outside the text');
assert(
  !/>\{\$t\('ai\.panel\.(send|stop)'\)\}/.test(composer),
  'the in-field button is icon-only; the send/stop wording stays in aria-label and title attributes'
);
assert(/padding-right:/.test(composer), 'the textarea reserves room so typed text never slides under the button');
// The in-field button owns the bottom-right corner, which is exactly where the native resize grip
// lives - leaving `resize: vertical` would leave a control under the button that the user can
// only half-grab. The chat box grows by its own rows/min-height, not by dragging.
assert(/resize:\s*none/.test(composer), 'the chat box drops the native resize handle: the button owns that corner');
// The button is positioned against the .field box, so the textarea has to fill that box. When the
// field wrapper lost its flex stretch the textarea fell back to the browser's default width and the
// button sat stranded at the box edge - a gap that reads as oversized padding, invisible to a test
// that only checks that the button is inside .field.
assert(
  /\.field\s*\{[^}]*display:\s*flex/.test(composer),
  'the .field box stretches the textarea, or the in-field button no longer hugs the text it guards'
);

// The honest cue and the scroll rules. The phase is derived once, in AIPanel, from the chat state
// and the busy flag - two components each guessing where a turn stands is exactly how the stale
// cue survived - and the transcript only renders what it is handed, conditionally, so the spinner
// never stacks on top of work already visible. And a message the user just sent has to re-pin the
// view: reading an old answer when one was asked is the one time staying put is wrong.
assert(
  /<ChatTranscript[^>]*phase=\{/.test(panel),
  'AIPanel hands the transcript the turn phase; the cue is derived in exactly one place'
);
assert(
  /role="status"/.test(transcript) && /\{#if phase\}/.test(transcript) && !/function thinking\(\)/.test(transcript),
  'the transcript renders the handed-down phase as a live region and no longer guesses the turn state itself'
);
assert(
  /lastUserSeq\s*=\s*last\.seq/.test(transcript) && /follow\s*=\s*true/.test(transcript),
  'the user\'s own newest message re-pins the transcript to the bottom'
);

// The empty panel. One long paragraph pinned to the top made a tall, empty chat look
// broken: text at the ceiling, blank below. The greeting lives in the middle of the
// space it will grow into, as a short title over one short line - and it is gone the
// moment the conversation starts.
assert(
  /\{#if rows\.length === 0\}\s*<div class="empty-state"/.test(transcript) &&
    /ai\.panel\.empty\.title/.test(transcript) &&
    /ai\.panel\.empty\.hint/.test(transcript),
  'ChatTranscript centers a two-line empty state (title + hint), not a top-pinned paragraph'
);
assert(!/class="empty"/.test(transcript), 'the old top-pinned .empty paragraph is gone');

// ThinkingRow - the model's visible deliberation. While live the one-line cue is the status
// region; the streaming body is aria-hidden, because role="status" re-announces its whole text on
// every change and a live thinking row changes every couple hundred milliseconds - an
// announcement storm. The summary is readable on demand once the row finalizes. The finalized
// toggle's purpose only aria-label spells out, because "Thought" over an icon reads as decoration
// to a screen reader.
const thinkingRow = stripComments(readFileSync(join(HERE, 'ThinkingRow.svelte'), 'utf8'));
assert(
  !/<div class="live" role="status">/.test(thinkingRow),
  'the live thinking region is not itself role="status": that node is what streams'
);
assert(
  /class="label cue" role="status"/.test(thinkingRow),
  'the thinking cue label is the status region, so assistive tech hears the phase, not the deltas'
);
assert(
  /class="body" aria-hidden="true"/.test(thinkingRow),
  'the streaming thinking body is hidden from assistive tech while it streams'
);
assert(/aria-label=\{/.test(thinkingRow), 'the thinking toggle button carries an aria-label');

// The watchdog layer: when the send RPC settles, a transcript still reporting a running turn has
// missed its terminal event and nothing else will close it. The panel has to close it locally -
// without this, one lost `done` shuts the chat to the next message until restart.
assert(
  /endStaleAIChat\(chatId\)/.test(panel),
  'AIPanel closes a stale running turn when its send RPC has settled'
);

console.log('aiPanelMarkup.test.ts passed');
