import { writable, type Writable } from 'svelte/store';
import { getRuntime } from '../backend/context';
import {
  folders, connections, sessions, identities,
  vaultUnlocked, transfers, transferCompleted, pendingHostKey, enqueuePeerTrust,
  pingResults, pingRunning, editingFiles, activeTabId, updateStatus,
  type Session, type SessionEmbed,
  type TransferItem, type HostKeyEvent, type PeerTrustEvent, type PingResult,
} from '../stores/appState';
import {
  appendPendingTerminalOutput,
  clearPendingTerminalOutput,
  clearTerminalOutputConsumer,
  decodeTerminalOutput,
  hasTerminalOutputConsumer,
} from '../terminal/outputBuffer';
import { disposeTerminal } from '../lib/terminalPool';
import { uploadFile } from '../api/remoteFs';
import type { UpdateStatus } from '../api/update';
import { onDiscoveryTreeChanged } from '../stores/discoveryState';
import {
  upsertSurface,
  removeSurface,
  clearSurfaces,
  type Surface,
} from '../stores/surfaceState';
import {
  openDialog,
  closeDialog,
  setDialogError,
  activeDialog,
  type PluginDialog,
} from '../stores/dialogState';
import { nodeDetailsTarget, requestNodeDetailsReload } from '../stores/nodeDetailsState';
import { removeLocalTerminal } from '../stores/localTerminalState';
import {
  enqueuePassphrasePrompt,
  dropPassphrasePrompt,
  type PassphrasePromptEvent,
} from '../stores/passphrasePromptState';
import { enqueueAgentConfirm, dropAgentConfirm, type AgentConfirmEvent } from '../stores/agentConfirmState';
import { subscribeAIEvents } from './aiEvents';

// SFTPReady is a one-shot broadcast emitted once per session right after the
// remote filesystem is up. A FileTree component mounts only after its session
// reaches 'ready', so on fast (warm) connections the event can fire before the
// component subscribes — and a component that remounts (e.g. a tab dragged
// between tiles) would miss it too. We latch the readiness here at app-init,
// where a single always-on listener can never miss it, and expose it as a store
// so any (re)mounting FileTree can recover the session's ready state + initial
// path. Value = the session's initial remote path.
export const sftpReadyPaths = writable<Map<string, string>>(new Map());

/**
 * Latches that a session's remote filesystem is up, with the path its FileTree should open at.
 * Besides the event listener below, the detach flow calls this: the latch lives in one window's
 * memory, and a tab arriving from another window can only recover readiness from its snapshot.
 */
export function latchSftpReady(sessionId: string, initialPath = '/'): void {
  sftpReadyPaths.update((m) => {
    const next = new Map(m);
    next.set(sessionId, initialPath);
    return next;
  });
}

// SFTPUnavailable is the counterpart of SFTPReady: the backend says the file
// browser will never come up, and why - "unavailable" (the server rejected the
// subsystem) or "timeout" (it accepted the request and never started it, the
// shape of an SSH-only server without sftp). The terminal is unaffected either
// way; the file pane must stop waiting for a ready event that will never arrive
// and say so, instead of spinning "Connecting SFTP..." forever.
// Value = the reason code, mapped to copy by the pane.
export const sftpUnavailability = writable<Map<string, string>>(new Map());

// Drop one session from a per-session Map store, keeping the instance if the
// session was not in it - a no-op update would still wake every subscriber.
// The two sftp latches share this because both are cleared by both session-end
// events, and a latch left behind would brand a future session's pane.
function dropSessionFrom(store: Writable<Map<string, string>>, sessionId: string): void {
  store.update((m) => {
    if (!m.has(sessionId)) return m;
    const next = new Map(m);
    next.delete(sessionId);
    return next;
  });
}

/**
 * The questions that stop a connection until the user answers: the SSH host key, the remote
 * identity a plugin protocol presents, the passphrase of an encrypted key, and a signature the
 * forwarded agent was asked for (ADR-022).
 *
 * They are registered here rather than in the main list because they are one subject, and a change
 * to how one of them is raised should be read next to the others - not found by scrolling a list of
 * every event the app has.
 */
function subscribeTrustPrompts(rt: NonNullable<ReturnType<typeof getRuntime>>): void {
  rt.EventsOn('HostKeyRequired', (data: HostKeyEvent) => {
    pendingHostKey.set(data);
  });

  rt.EventsOn('PeerTrustRequired', (data: PeerTrustEvent) => {
    enqueuePeerTrust(data);
  });

  rt.EventsOn('PassphraseRequired', (data: PassphrasePromptEvent) => {
    if (!data?.requestId) return;
    enqueuePassphrasePrompt(data);
  });

  // Sent however the wait ended - answered, cancelled, or the session closed underneath it - so a
  // dialog never stays up for a connection that has stopped listening.
  rt.EventsOn('PassphrasePromptClosed', (data: { requestId: string }) => {
    if (!data?.requestId) return;
    dropPassphrasePrompt(data.requestId);
  });

  rt.EventsOn('AgentConfirmRequired', (data: AgentConfirmEvent) => enqueueAgentConfirm(data));

  // Sent however the wait ended - answered, timed out, or the session closed - so a dialog cannot
  // be answered after the request it asks about has already been decided.
  rt.EventsOn('AgentConfirmClosed', (data: { requestId: string }) => {
    if (!data?.requestId) return;
    dropAgentConfirm(data.requestId);
  });

  // An AI tool call waiting for approval is the same shape as the two above - one request id, one
  // dialog, one withdrawal event whichever way the wait ended - and its chat steps ride the same
  // pass, keyed by the chat id each one names.
  subscribeAIEvents(rt);
}

/**
 * Every producer of terminal bytes, funnelled into the one buffer.
 *
 * Grouped for the same reason as subscribeTrustPrompts above: these are one subject, not one
 * event each. A tab's renderer may not have mounted when its first bytes arrive - a session that
 * connected warm, a surface a plugin started writing to immediately - and dropping those bytes
 * loses the start of the output. Every producer therefore buffers by the same rule, and adding a
 * producer means adding a line here rather than finding the other two by scrolling.
 *
 * `hasTerminalOutputConsumer` is the handover: once Terminal.svelte has subscribed for an id it
 * takes the bytes directly and this funnel stops buffering for it.
 */
function subscribeTerminalOutput(rt: NonNullable<ReturnType<typeof getRuntime>>): void {
  rt.EventsOn('TerminalOutput', (data: { sessionId: string; output: string }) => {
    if (!data?.sessionId) return;
    if (hasTerminalOutputConsumer(data.sessionId)) return;
    appendPendingTerminalOutput(data.sessionId, decodeTerminalOutput(data.output));
  });

  rt.EventsOn('PluginSurfaceOutput', (data: { surfaceId: string; data: string }) => {
    if (!data?.surfaceId) return;
    if (hasTerminalOutputConsumer(data.surfaceId)) return;
    appendPendingTerminalOutput(data.surfaceId, decodeTerminalOutput(data.data));
  });

  rt.EventsOn('LocalTerminalOutput', (data: { id: string; data: string }) => {
    if (!data?.id) return;
    if (hasTerminalOutputConsumer(data.id)) return;
    appendPendingTerminalOutput(data.id, decodeTerminalOutput(data.data));
  });
}

/**
 * A local shell ending, whichever side ended it: the user closed the tab, typed `exit`, or the
 * process died.
 *
 * Its own function rather than a block in the main list because subscribeToEvents is at its size
 * budget - which is the honest reason, and the grouping it forces is the right one anyway: the
 * tab, its pooled terminal and any buffered bytes are released together, and a local terminal id
 * is never reused, so nothing else will ever come to collect them.
 */
function subscribeLocalTerminalLifecycle(rt: NonNullable<ReturnType<typeof getRuntime>>): void {
  rt.EventsOn('LocalTerminalClosed', (data: { id: string }) => {
    if (!data?.id) return;
    removeLocalTerminal(data.id);
    disposeTerminal(data.id);
    clearPendingTerminalOutput(data.id);
  });
}

// Ping in its two event flavours: the streamed results and the cycle bracket
// around them. Its own function because subscribeToEvents is at its size
// budget, and both events belong to one piece of UI state anyway.
function subscribePing(rt: NonNullable<ReturnType<typeof getRuntime>>): void {
  rt.EventsOn('PingUpdated', (data: PingResult[]) => {
    const map = new Map<string, PingResult>();
    if (Array.isArray(data)) {
      for (const r of data) map.set(r.connectionId, r);
    }
    pingResults.set(map);
  });

  // The cycle bracket gates the manual re-ping button: without it a click
  // during a running cycle only ever logged "cycle skipped, previous still
  // running" and looked dead.
  rt.EventsOn('PingCycleUpdated', (data: { running: boolean }) => {
    pingRunning.set(!!data?.running);
  });
}

// The file browser's two one-shot verdicts, kept together: SFTPReady says where
// to open, SFTPUnavailable says why nothing will open. A pane needs both from
// the latch stores, because either can fire while its component is unmounted.
function subscribeFileBrowser(rt: NonNullable<ReturnType<typeof getRuntime>>): void {
  rt.EventsOn('SFTPReady', (data: { sessionId: string; initialPath?: string }) => {
    if (!data?.sessionId) return;
    latchSftpReady(data.sessionId, data.initialPath || '/');
  });

  rt.EventsOn('SFTPUnavailable', (data: { sessionId: string; reason?: string }) => {
    if (!data?.sessionId) return;
    sftpUnavailability.update((m) => {
      const next = new Map(m);
      next.set(data.sessionId, data.reason || 'unavailable');
      return next;
    });
  });
}

export function subscribeToEvents(): void {
  const rt = getRuntime();
  if (!rt) return;

  subscribeTerminalOutput(rt);
  subscribeLocalTerminalLifecycle(rt);
  subscribePing(rt);
  subscribeFileBrowser(rt);

  rt.EventsOn('SessionStateChanged', (data: Session) => {
    if (data.state === 'closed') {
      dropSessionFrom(sftpReadyPaths, data.sessionId);
      dropSessionFrom(sftpUnavailability, data.sessionId);
      disposeTerminal(data.sessionId);
    }
    sessions.update(list => {
      if (data.state === 'closed') {
        return list.filter(s => s.sessionId !== data.sessionId);
      }
      const idx = list.findIndex(s => s.sessionId === data.sessionId);
      if (idx >= 0) {
        list[idx] = { ...list[idx], ...data };
        return [...list];
      }
      return [...list, data];
    });
  });

  // Plugin-owned tabs (ADR-015). Opened and Changed carry the whole surface, so both are one
  // upsert: an event that arrives twice leaves the store in the same place, which matters because
  // a plugin restarting republishes what it holds.
  rt.EventsOn('PluginSurfaceOpened', (data: Surface) => {
    if (!data?.surfaceId) return;
    upsertSurface(data);
    // Focus the new tab. Opened only — a Changed for a title or a state must not
    // yank the user out of whatever they switched to since. activeTabId is
    // the active TAB id (TileGroup already stores surface ids in it); reconcile
    // step 5 would otherwise pull focus straight back to the session the tab was
    // opened from, and the surface would appear behind it.
    activeTabId.set(data.surfaceId);
  });

  rt.EventsOn('PluginSurfaceChanged', (data: Surface) => {
    if (!data?.surfaceId) return;
    upsertSurface(data);
  });

  rt.EventsOn('PluginSurfaceClosed', (data: { surfaceId: string }) => {
    if (!data?.surfaceId) return;
    removeSurface(data.surfaceId);
    // The pooled xterm instance and any buffered bytes go with it: a surface id is never reused,
    // so nothing else will ever come to collect them.
    disposeTerminal(data.surfaceId);
    clearPendingTerminalOutput(data.surfaceId);
  });

  // Plugin dialogs (ADR-015). At most one is open at a time, which the host enforces, so the
  // frontend never holds a list.
  rt.EventsOn('PluginDialogOpened', (data: PluginDialog) => {
    if (!data?.dialogId) return;
    openDialog(data);
  });

  rt.EventsOn('PluginDialogClosed', (data: { dialogId: string }) => {
    if (!data?.dialogId) return;
    closeDialog(data.dialogId);
  });

  rt.EventsOn(
    'PluginDialogError',
    (data: { dialogId: string; message: string; fieldErrors: Record<string, string> }) => {
      if (!data?.dialogId) return;
      setDialogError(data.dialogId, data.message ?? '', data.fieldErrors ?? {});
    }
  );

  // A plugin pushed a newer panel for a node (ADR-015 §3). The event carries no snapshot: the
  // panel re-reads through DescribeDiscoveryNode, so one reader path serves the first open and
  // every refresh — the rule DiscoveryTreeChanged already follows for the tree.
  rt.EventsOn(
    'PluginNodeDetails',
    (data: { connectionId: string; pluginId: string; nodeId: string }) => {
      if (!data?.nodeId) return;
      requestNodeDetailsReload(data.connectionId, data.pluginId, data.nodeId);
    }
  );

  rt.EventsOn('SessionEmbedReady', (data: { sessionId: string; embed: SessionEmbed }) => {
    sessions.update(list => {
      const idx = list.findIndex(s => s.sessionId === data.sessionId);
      if (idx < 0) return list;
      list[idx] = {
        ...list[idx],
        surface: 'embed',
        embed: data.embed,
      };
      return [...list];
    });
  });

  rt.EventsOn('SessionClosed', (data: { sessionId: string }) => {
    clearPendingTerminalOutput(data.sessionId);
    clearTerminalOutputConsumer(data.sessionId);
    disposeTerminal(data.sessionId);
    dropSessionFrom(sftpReadyPaths, data.sessionId);
    dropSessionFrom(sftpUnavailability, data.sessionId);
    sessions.update(list => list.filter(s => s.sessionId !== data.sessionId));
  });

  rt.EventsOn('TransferProgress', (data: TransferItem) => {
    // Byte transfers refresh trees only when they succeed; remote operations
    // (delete/chmod/chown) mutate the tree even on failure/cancel (partial
    // effect), so signal a refresh on any terminal state for those.
    const isOp = data.kind === 'delete' || data.kind === 'chmod' || data.kind === 'chown';
    const isTerminal = data.state === 'completed' || data.state === 'failed' || data.state === 'cancelled';
    const shouldRefresh = data.state === 'completed' || (isOp && isTerminal);
    transfers.update(list => {
      const idx = list.findIndex(t => t.id === data.id);
      if (idx >= 0) {
        list[idx] = { ...list[idx], ...data };
      } else {
        list = [...list, data];
      }
      if (shouldRefresh) {
        transferCompleted.set({ ...data });
      }
      return [...list];
    });
  });

  subscribeTrustPrompts(rt);

  // The backend runs the check once the vault opens and emits only when there is something to
  // report, so this listener is the whole of the banner's plumbing. GetUpdateStatus covers the
  // reverse race, where the check finished before the frontend was listening.
  rt.EventsOn('UpdateAvailable', (status: UpdateStatus) => {
    updateStatus.set(status);
  });

  // ADR-014. The payload names the changed node, but the read side is a
  // whole-connection snapshot, so the store refetches by connectionId and
  // ignores nodeId beyond using it as the "something moved" signal. The backend
  // already coalesces these at 100 ms per node.
  rt.EventsOn('DiscoveryTreeChanged', (data: { connectionId: string; nodeId?: string }) => {
    onDiscoveryTreeChanged(data?.connectionId ?? '');
  });

  rt.EventsOn('VaultLocked', () => {
    vaultUnlocked.set(false);
    folders.set([]);
    connections.set([]);
    sessions.set([]);
    identities.set([]);
    // Surfaces and dialogs belong to sessions that no longer exist; leaving them on screen would
    // show a plugin's tabs and modals over a locked vault.
    clearSurfaces();
    activeDialog.set(null);
    nodeDetailsTarget.set(null);
  });

  rt.EventsOn('FileEdited', (data: { localPath: string }) => {
    const path = data?.localPath;
    if (!path) return;
    editingFiles.update((map) => {
      const entry = map.get(path);
      if (entry) {
        uploadFile(entry.sessionId, path, entry.remotePath);
        const next = new Map(map);
        next.delete(path);
        return next;
      }
      return map;
    });
  });
}
