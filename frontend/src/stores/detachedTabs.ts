// Tabs that live in a detached window right now (ADR-024).
//
// The tab's record stays in its own store - the tree still shows the connection as open, and the
// session's state changes still arrive - so this set is what keeps it out of this window's grid
// and its Ctrl+Tab cycle.
import { writable, get } from 'svelte/store';

export const detachedTabIds = writable<Set<string>>(new Set());

/** True while a detached window is being dragged over this one: releasing it here returns its tab. */
export const returnDropHover = writable(false);

export function isDetached(tabId: string): boolean {
  return get(detachedTabIds).has(tabId);
}

export function markDetached(tabId: string): void {
  detachedTabIds.update((s) => (s.has(tabId) ? s : new Set(s).add(tabId)));
}

export function markReturned(tabId: string): void {
  detachedTabIds.update((s) => {
    if (!s.has(tabId)) return s;
    const next = new Set(s);
    next.delete(tabId);
    return next;
  });
}
