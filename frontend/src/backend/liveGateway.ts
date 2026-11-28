// Moves the untyped `window as any` access to exactly one place, so the rest
// of the codebase interacts with the Wails bridge only through the typed
// AppGateway/RuntimeGateway interfaces.
import type { AppGateway, RuntimeGateway } from './gateway';
import { detachedGateway, type DetachedWindowBridge } from './detachedGateway';

/**
 * Resolves the Wails bridge for whichever window this bundle is running in.
 *
 * There are three. The main window binds `App` in package main; the log viewer is a separate
 * process that binds `LogViewerApp` in package logwindow, and Wails builds the path from those
 * names, so the two land in different places. The viewer runs this same bundle, and when the
 * lookup knew only about the first path every backend call it made returned the fallback -
 * which is how its captions rendered as raw message keys instead of text.
 *
 * The viewer's object implements a small part of AppGateway, which is why every member is
 * optional and callBackend probes for the method before calling it.
 *
 * A detached session window (ADR-024) binds `DetachedWindowApp` in package detachwin, whose
 * single `Call` forwards to the main process; detachedGateway turns it back into the full surface.
 */
export function liveApp(): AppGateway | null {
  const go = (window as any).go;
  const detached = go?.detachwin?.DetachedWindowApp as DetachedWindowBridge | undefined;
  if (detached) return detachedGateway(detached);
  return ((go?.main?.App ?? go?.logwindow?.LogViewerApp) as AppGateway) ?? null;
}

/** The detached window's own controls (Init, Ready, ReturnToMain, ...), or null in other windows. */
export function liveDetachedWindow(): unknown {
  return (window as any).go?.detachwin?.DetachedWindowApp ?? null;
}

export function liveRuntime(): RuntimeGateway | null {
  return ((window as any).runtime as RuntimeGateway) ?? null;
}
