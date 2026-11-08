// What a detached window does for itself (ADR-024). The window shows exactly one tab; every
// backend call it makes runs in the main process, so all that lives here is the window's own
// lifecycle: show the tab it was handed, answer the snapshot requests, close when the tab is gone.
import { activeTabId, sessions, vaultUnlocked } from '../stores/appState';
import { surfaces, resolveTab, upsertSurface, type Surface } from '../stores/surfaceState';
import { localTerminals, upsertLocalTerminal, type LocalTerminal } from '../stores/localTerminalState';
import { stageSnapshot, type TabKind } from '../terminal/tabSnapshot';
import { getDetachedControls } from '../backend/detachedContext';
import { captureTabSnapshot } from './detachActions';
import { closeTab } from './tabActions';

export interface DetachedTab {
  tabId: string;
  kind: TabKind;
  title: string;
}

function seedRecord(kind: TabKind, record: unknown): void {
  if (!record) return;
  if (kind === 'session') {
    const s = record as { sessionId: string };
    sessions.update((list) => [...list.filter((x) => x.sessionId !== s.sessionId), record as any]);
  } else if (kind === 'local') {
    upsertLocalTerminal(record as LocalTerminal);
  } else {
    upsertSurface(record as Surface);
  }
}

/** Shows the tab the main process handed this window, with the state it had there. */
export async function bootDetachedWindow(): Promise<DetachedTab | null> {
  const controls = getDetachedControls();
  if (!controls) return null;
  const init = await controls.Init();
  if (!init?.tabId) return null;
  if (init.snapshot) {
    seedRecord(init.kind, init.snapshot.tab);
    stageSnapshot(init.tabId, init.snapshot);
  }
  activeTabId.set(init.tabId);
  // This process never unlocks the vault itself; the main process only lets a tab out while it is
  // unlocked, and a later lock arrives as the VaultLocked event like in any window.
  vaultUnlocked.set(true);
  return { tabId: init.tabId, kind: init.kind, title: init.title };
}

/** The main process asked for the tab's current state: the tab is going back, or the lock is near. */
export async function answerSnapshotRequest(tabId: string): Promise<void> {
  const controls = getDetachedControls();
  const tab = resolveTab(tabId);
  if (!controls || !tab) return;
  await controls.SendSnapshot(await captureTabSnapshot(tabId, tab));
}

export async function returnToMain(at?: { x: number; y: number }): Promise<void> {
  await getDetachedControls()?.ReturnToMain(Math.round(at?.x ?? 0), Math.round(at?.y ?? 0));
}

export async function disconnectAndClose(tabId: string): Promise<void> {
  await closeTab(tabId);
  await getDetachedControls()?.CloseWindow();
}

/**
 * Closes the window once its tab is gone - the remote end exited, the plugin closed its surface.
 * Only this tab's disappearance counts: the stores also learn about every other session's state,
 * because events are broadcast, and those must not close this window.
 */
export function watchOwnTab(tabId: string): () => void {
  let seen = false;
  let closed = false;
  const check = () => {
    const present = !!resolveTab(tabId);
    if (present) seen = true;
    else if (seen && !closed) {
      closed = true;
      void getDetachedControls()?.CloseWindow();
    }
  };
  const offs = [sessions.subscribe(check), surfaces.subscribe(check), localTerminals.subscribe(check)];
  return () => offs.forEach((off) => off());
}
