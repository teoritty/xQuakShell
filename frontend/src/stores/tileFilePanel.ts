// frontend/src/stores/tileFilePanel.ts
// Per-tile UI state: which tiles currently have their right-hand column
// collapsed. That column carries either the file browser or the AI chat, so
// collapsing a tile hides whichever of the two stands there. Kept separate from
// the pure tile geometry model (lib/tiles/*) — this is a view preference keyed
// by tile id, not placement data.

import { writable } from 'svelte/store';
import { tileLayout } from './tileLayout';

/** Ids of tiles whose right-hand column - file browser or AI chat - is collapsed. */
export const collapsedTileFilePanels = writable<Set<string>>(new Set());

export function toggleTileFilePanel(tileId: string): void {
  collapsedTileFilePanels.update((set) => {
    const next = new Set(set);
    if (next.has(tileId)) next.delete(tileId);
    else next.add(tileId);
    return next;
  });
}

/** Spell the flag rather than flip it: paths that know the state they want (a chat borrowing
 * the column, § below) must land on it regardless of what they last read. */
export function setTileFilePanelCollapsed(tileId: string, collapse: boolean): void {
  collapsedTileFilePanels.update((set) => {
    if (set.has(tileId) === collapse) return set;
    const next = new Set(set);
    if (collapse) next.add(tileId);
    else next.delete(tileId);
    return next;
  });
}

// The chat shares the right column with the file browser, and the collapse flag hides that
// column - chat included. But the flag is the user's own layout choice, so a chat may only
// borrow it: arriving at a collapsed ear asks for the column open (a handover that rendered
// invisibly would read as a lost conversation), and leaving hands back exactly what the tile
// had. `collapse === null` in both answers means "leave the flag alone".

/** What the tile should do with its collapse flag when a chat becomes its right column. */
export function borrowEarForChat(collapsed: boolean): { borrowed: boolean; collapse: boolean | null } {
  return { borrowed: collapsed, collapse: collapsed ? false : null };
}

/** What the tile should restore when the chat leaves; the caller keeps `borrowed` between the two. */
export function returnEarAfterChat(borrowed: boolean): boolean | null {
  return borrowed ? true : null;
}

// Drop ids for tiles that no longer exist so the set can't grow unbounded across
// a long session. Tile ids are never reused, so this is purely housekeeping.
tileLayout.subscribe((layout) => {
  const live = new Set(layout.tiles.map((t) => t.id));
  collapsedTileFilePanels.update((set) => {
    let changed = false;
    const next = new Set<string>();
    for (const id of set) {
      if (live.has(id)) next.add(id);
      else changed = true;
    }
    return changed ? next : set;
  });
});
