// Moving a tab out of the main window and back (ADR-024), from the main window's side.
//
// Order is the whole point of this file. Going out: the hub starts holding the tab's output back,
// THEN the snapshot is taken, THEN the window opens - so no byte lands between the screen the new
// window shows and the first live one it receives. Coming back: the snapshot is staged, the tab
// is placed and focused, and only then is the hub told to release what it held.
import { get } from 'svelte/store';
import { activeTabId, sessions } from '../stores/appState';
import { surfaces, resolveTab, tabTitle, type Tab } from '../stores/surfaceState';
import { localTerminals } from '../stores/localTerminalState';
import { detachedTabIds, isDetached, markDetached, markReturned, returnDropHover } from '../stores/detachedTabs';
import { moveTabToTile } from '../stores/tileLayout';
import { captureParts, stageSnapshot, type TabSnapshot } from '../terminal/tabSnapshot';
import { serializeTerminal } from '../lib/terminalSnapshot';
import { disposeTerminal } from '../lib/terminalPool';
import { getRuntime } from '../backend/context';
import { latchSftpReady, sftpReadyPaths } from '../events/subscribe';
import { prepareDetachTab, detachTabRpc, ackDetachedTabReturned, detachDropPoint, cancelDetachTab } from '../api/detach';
import { openSession } from './sessionActions';

/** Emitted by the main process when a tab comes back; mirrors detachwin.EventTabReturned. */
export const EVENT_TAB_RETURNED = 'DetachedTabReturned';
/** A detached window is dragged over this one, or left it; mirrors detachwin.EventDragHover. */
export const EVENT_DRAG_HOVER = 'DetachedDragHover';

export interface ReturnedTab {
  tabId: string;
  snapshot: TabSnapshot | null;
  dropX: number;
  dropY: number;
}

const inFlight = new Set<string>();

const nextFrame = () => new Promise<void>((resolve) => setTimeout(resolve, 0));

function tabRecord(tab: NonNullable<Tab>): unknown {
  if (tab.kind === 'session') return tab.session;
  if (tab.kind === 'local') return tab.local;
  return tab.surface;
}

/** Everything the other window needs to draw this tab as it is now. */
export async function captureTabSnapshot(tabId: string, tab: NonNullable<Tab>): Promise<TabSnapshot> {
  const parts = await captureParts(tabId);
  return {
    kind: tab.kind,
    tab: tabRecord(tab),
    terminal: await serializeTerminal(tabId),
    logLines: parts.logLines,
    remotePane: parts.remotePane,
    localPane: parts.localPane,
    // SFTP readiness is one window's latch of a one-shot event; the other window can only get it
    // from here, and without it the moved tab's file pane never leaves "Connecting sftp".
    sftpReadyPath: tab.kind === 'session' ? get(sftpReadyPaths).get(tabId) : undefined,
  };
}

/**
 * Where the new window opens: under the pointer for a drag (the title bar just below it), or
 * wherever the OS puts new windows for a button or a menu.
 */
function placement(at?: { x: number; y: number }) {
  if (!at) return { x: 0, y: 0, width: 0, height: 0 };
  // Not clamped at zero: a monitor left of or above the primary has negative coordinates.
  return { x: Math.round(at.x) - 120, y: Math.round(at.y) - 16, width: 0, height: 0 };
}

export async function detachTab(tabId: string, at?: { x: number; y: number }): Promise<void> {
  if (inFlight.has(tabId) || isDetached(tabId)) return;
  const tab = resolveTab(tabId);
  if (!tab) return;
  inFlight.add(tabId);
  let prepared = false;
  try {
    await prepareDetachTab(tabId);
    prepared = true;
    const snapshot = await captureTabSnapshot(tabId, tab);
    await detachTabRpc({ tabId, kind: tab.kind, title: tabTitle(tab), snapshot, ...placement(at) });
    markDetached(tabId);
    await nextFrame();
    // The xterm instance is let go once the grid has dropped the tab: the window that now shows
    // it has its own, and a return rebuilds this one from that window's snapshot.
    disposeTerminal(tabId);
  } catch {
    // callBackend already showed the error; the tab stays where it was, and the output the hub
    // started holding at Prepare comes back to it now rather than when the preparation lapses.
    if (prepared) await cancelDetachTab(tabId);
  } finally {
    inFlight.delete(tabId);
  }
}

/**
 * The end of a tab drag that left the page. The webview cannot tell where outside itself the drag
 * ended, so the backend reads the pointer; only a drop beside the main window detaches, and a drag
 * abandoned over it stays an ordinary tile move.
 */
export async function detachIfDraggedOut(tabId: string): Promise<void> {
  const p = await detachDropPoint();
  if (p?.outside) await detachTab(tabId, { x: p.x, y: p.y });
}

/** How long "open in separate window" waits for a connection to come up before leaving it be. */
const CONNECT_WAIT_MS = 120_000;

/**
 * Resolves true once the session is ready, false if it fails, closes or takes too long. A
 * connection that failed stays in the main window: that is where its error and the reconnect
 * controls are, and an empty new window would only hide them.
 */
function whenReady(sessionId: string): Promise<boolean> {
  return new Promise((resolve) => {
    let off: () => void = () => {};
    const timer = setTimeout(() => finish(false), CONNECT_WAIT_MS);
    function finish(ok: boolean) {
      clearTimeout(timer);
      queueMicrotask(() => off());
      resolve(ok);
    }
    off = sessions.subscribe((list) => {
      const s = list.find((x) => x.sessionId === sessionId);
      if (!s || s.state === 'error' || s.state === 'closed') finish(false);
      else if (s.state === 'ready') finish(true);
    });
  });
}

/** The tree's "Open in separate window": move the connection's open session, or connect first. */
export async function openConnectionInWindow(connectionId: string): Promise<void> {
  const open = get(sessions).find(
    (s) => s.connectionId === connectionId && !isDetached(s.sessionId) && s.state !== 'error',
  );
  const sessionId = open?.sessionId ?? (await openSession(connectionId));
  if (!sessionId) return;
  if (await whenReady(sessionId)) await detachTab(sessionId);
}

/** The tile under a screen point, or '' when the point is not over one of this window's tiles. */
function tileAtScreenPoint(x: number, y: number): string {
  if ((x === 0 && y === 0) || typeof document === 'undefined') return '';
  // The point is in physical pixels (GetCursorPos); the page measures in CSS pixels.
  const dpr = window.devicePixelRatio || 1;
  const frameX = (window.outerWidth - window.innerWidth) / 2;
  const frameTop = window.outerHeight - window.innerHeight - frameX;
  const el = document.elementFromPoint(x / dpr - window.screenX - frameX, y / dpr - window.screenY - frameTop);
  return (el?.closest('[data-tile-id]') as HTMLElement | null)?.dataset.tileId ?? '';
}

export async function handleTabReturned(e: ReturnedTab): Promise<void> {
  returnDropHover.set(false);
  if (!e?.tabId) return;
  markReturned(e.tabId);
  if (!resolveTab(e.tabId)) {
    // Its session ended while it was away. Nothing to show and nothing to focus; the hub is still
    // told, so it stops holding output for an id that will never be acknowledged otherwise.
    await ackDetachedTabReturned(e.tabId);
    return;
  }
  if (e.snapshot) {
    stageSnapshot(e.tabId, e.snapshot);
    if (e.snapshot.sftpReadyPath) latchSftpReady(e.tabId, e.snapshot.sftpReadyPath);
  }
  const tile = tileAtScreenPoint(e.dropX, e.dropY);
  if (tile) moveTabToTile(e.tabId, tile);
  activeTabId.set(e.tabId);
  await nextFrame();
  await ackDetachedTabReturned(e.tabId);
}

/** Forgets a detached tab whose session, surface or shell ended while it was in another window. */
export function watchDetachedTabs(): () => void {
  const prune = () => {
    const present = new Set([
      ...get(sessions).map((s) => s.sessionId),
      ...get(surfaces).map((s) => s.surfaceId),
      ...get(localTerminals).map((t) => t.id),
    ]);
    for (const id of get(detachedTabIds)) {
      if (!present.has(id)) markReturned(id);
    }
  };
  const offs = [sessions.subscribe(prune), surfaces.subscribe(prune), localTerminals.subscribe(prune)];
  return () => offs.forEach((off) => off());
}

/** Wires the main window's side of detached windows; called once by App. */
export function startDetachedTabs(): () => void {
  const stopWatching = watchDetachedTabs();
  const rt = getRuntime();
  const offs = [
    rt?.EventsOn(EVENT_TAB_RETURNED, (e: ReturnedTab) => void handleTabReturned(e)),
    rt?.EventsOn(EVENT_DRAG_HOVER, (e: { inside?: boolean }) => returnDropHover.set(!!e?.inside)),
  ];
  return () => {
    stopWatching();
    for (const off of offs) if (typeof off === 'function') off();
  };
}
