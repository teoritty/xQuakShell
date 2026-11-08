// frontend/src/stores/tileLayout.ts
// Reactive glue between the pure tile modules and the app. Placement-only:
// it reconciles the layout whenever the open tabs or the active one change, and
// exposes the user-gesture actions. It NEVER opens/closes sessions or surfaces.

import { writable, get } from 'svelte/store';
import { sessions, activeTabId } from './appState';
import { surfaces } from './surfaceState';
import { localTerminals } from './localTerminalState';
import { detachedTabIds } from './detachedTabs';
import type { TileLayout, Edge } from '../lib/tiles/types';
import { emptyLayout } from '../lib/tiles/types';
import { reconcile } from '../lib/tiles/reconcile';
import { splitOut, moveTab, reorient, swapTiles } from '../lib/tiles/operations';

export const tileLayout = writable<TileLayout>(emptyLayout());

/**
 * The tile tab currently being dragged, or null. Set on dragstart and cleared on
 * dragend. Drop targets read it during `dragover` (where the DataTransfer payload
 * is not yet readable) to decide whether the gesture splits, re-orients or moves.
 */
export const activeTileDrag = writable<{ tabId: string; sourceTileId: string } | null>(null);

// A tab is a session OR a plugin-owned surface (ADR-015). Surfaces are listed
// after sessions rather than merged by arrival time: order only decides where a
// batch of brand-new tabs lands inside one tile, and a surface is always the
// newer of the two anyway — it can only exist under a session that is already open.
function sync(): void {
  // A tab in a detached window (ADR-024) keeps its record, so the tree still shows it open, but
  // it must not be placed back into this window's grid behind the user's back.
  const detached = get(detachedTabIds);
  const ids = [
    ...get(sessions).map((s) => s.sessionId),
    ...get(surfaces).map((s) => s.surfaceId),
    ...get(localTerminals).map((t) => t.id),
  ].filter((id) => !detached.has(id));
  const active = get(activeTabId);
  tileLayout.update((l) => reconcile(l, ids, active));
}

// All three stores drive reconciliation. subscribe fires immediately, seeding
// the layout from whatever is already open. Leaving `surfaces` out is what made
// a plugin tab open into nothing: the surface existed, and reconcile stripped
// its id from every tile because it was not in the list it was given.
sessions.subscribe(sync);
surfaces.subscribe(sync);
localTerminals.subscribe(sync);
activeTabId.subscribe(sync);
detachedTabIds.subscribe(sync);

export function splitOutTile(tabId: string, targetTileId: string, edge: Edge): void {
  tileLayout.update((l) => splitOut(l, tabId, targetTileId, edge));
}

export function moveTabToTile(tabId: string, targetTileId: string): void {
  tileLayout.update((l) => moveTab(l, tabId, targetTileId));
}

export function reorientTile(tabId: string, edge: Edge): void {
  tileLayout.update((l) => reorient(l, tabId, edge));
}

export function swapTilesById(tabId: string, targetTileId: string): void {
  tileLayout.update((l) => swapTiles(l, tabId, targetTileId));
}

export function setDivider(divider: 'main' | 'cross', ratio: number): void {
  tileLayout.update((l) => ({ ...l, dividers: { ...l.dividers, [divider]: ratio } }));
}
