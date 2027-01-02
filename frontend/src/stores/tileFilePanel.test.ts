// The tile's right-hand column carries either the file browser or the AI chat, and the
// collapse flag hides whichever one stands there. These pins cover the store's
// deterministic setter and the borrow/return pair that keeps the flag the user's own:
// a chat arriving at a collapsed ear may only borrow the un-collapse, and it has to
// hand back the layout the tile was in when it leaves.
import { get } from 'svelte/store';
import {
  collapsedTileFilePanels,
  toggleTileFilePanel,
  setTileFilePanelCollapsed,
  borrowEarForChat,
  returnEarAfterChat,
} from './tileFilePanel';

function assert(c: boolean, m: string) {
  if (!c) throw new Error(m);
}

// The setter spells the flag directly. The header button toggles, but a chat arriving
// or leaving must land on a value it knows, not on a flip of state it never read.
setTileFilePanelCollapsed('t1', true);
assert(get(collapsedTileFilePanels).has('t1'), 'set(true) collapses the tile');
setTileFilePanelCollapsed('t1', true);
assert(get(collapsedTileFilePanels).has('t1'), 'set(true) over a collapsed tile is a no-op, not a flip');
setTileFilePanelCollapsed('t1', false);
assert(!get(collapsedTileFilePanels).has('t1'), 'set(false) opens the tile');
setTileFilePanelCollapsed('t2', true);
setTileFilePanelCollapsed('t1', true);
assert(get(collapsedTileFilePanels).has('t2'), 'the setter must not touch other tiles');
console.log('tileFilePanel: setTileFilePanelCollapsed passed');

// The borrow/return pair: the chat never writes the user's collapse state through
// the store - it borrows the un-collapse while it renders, and returns it on leave.
const borrowed = borrowEarForChat(true);
assert(borrowed.borrowed && borrowed.collapse === false, 'a chat arriving at a collapsed ear borrows the un-collapse');
const free = borrowEarForChat(false);
assert(!free.borrowed && free.collapse === null, "a chat arriving at an open ear touches nothing - the flag is the user's");
assert(returnEarAfterChat(true) === true, 'a borrowed un-collapse returns the ear collapsed when the chat leaves');
assert(returnEarAfterChat(false) === null, 'a chat that borrowed nothing has no layout to return');
console.log('tileFilePanel: borrow/return passed');

// The plain toggle stays the button's own. These two clicks are the whole user story:
// the first hides the ear chat and all, the second shows it again.
setTileFilePanelCollapsed('t3', false);
toggleTileFilePanel('t3');
assert(get(collapsedTileFilePanels).has('t3'), 'toggle collapses an open ear - the click that hides the chat too');
toggleTileFilePanel('t3');
assert(!get(collapsedTileFilePanels).has('t3'), 'toggle opens a collapsed ear - the click that brings the chat back');
console.log('tileFilePanel.test.ts passed');
