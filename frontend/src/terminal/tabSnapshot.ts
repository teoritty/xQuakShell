// A tab's state, packed to move between the main window and a detached one (ADR-024).
//
// The two windows are separate processes with separate JS heaps, so nothing can be handed over
// by reference: what a view shows has to be written out on one side and read back on the other.
// The snapshot is opaque to Go; only this module writes it and only this module reads it.

export type TabKind = 'session' | 'surface' | 'local';

export interface SnapshotLogLine {
  text: string;
  stream: 'stdout' | 'stderr';
}

/** The file panes of a session tab, by part key. */
export type PanePart = 'remotePane' | 'localPane';

/** Where a file pane stood when the tab moved. */
export interface PanePath {
  path: string;
}

export interface TabSnapshot {
  kind: TabKind;
  /** The tab's store record (Session, Surface or LocalTerminal), so the other window can show it at once. */
  tab: unknown;
  /** The terminal's screen and scrollback as @xterm/addon-serialize wrote it. */
  terminal?: string;
  /** A log surface's buffered lines, oldest first. */
  logLines?: SnapshotLogLine[];
  /** The directory each file pane had open, so a moved tab reopens where the user left it. */
  remotePane?: PanePath;
  localPane?: PanePath;
  /**
   * For a session tab, the SFTP ready path its window latched (events/subscribe). SFTPReady is a
   * one-shot broadcast that fires once, when the remote filesystem comes up - a window that opens
   * later can never hear it again, so without this field the moved tab's file pane sits on
   * "Connecting sftp" forever even though the session's SFTP is long up.
   */
  sftpReadyPath?: string;
}

type Part = 'terminal' | 'logLines' | PanePart;
type Source = () => Promise<unknown>;

const sources = new Map<string, Map<Part, Source>>();
const staged = new Map<string, Partial<Record<Part, unknown>>>();

/**
 * Lets a view that holds part of a tab's state in its own memory - a log surface's line buffer -
 * contribute that part when the tab moves. Returns the unregister function for onDestroy.
 */
export function registerSnapshotSource(tabId: string, part: Part, read: Source): () => void {
  let parts = sources.get(tabId);
  if (!parts) {
    parts = new Map();
    sources.set(tabId, parts);
  }
  parts.set(part, read);
  return () => {
    const current = sources.get(tabId);
    if (current?.get(part) !== read) return;
    current.delete(part);
    if (current.size === 0) sources.delete(tabId);
  };
}

/** Collects every registered part. A source that fails is left out: losing a log's history is
 * better than a tab that refuses to move. */
export async function captureParts(tabId: string): Promise<Pick<TabSnapshot, 'logLines' | 'remotePane' | 'localPane'>> {
  const out: Partial<Record<Part, unknown>> = {};
  for (const [part, read] of sources.get(tabId) ?? []) {
    try {
      out[part] = await read();
    } catch {
      // Deliberately silent; see the doc comment.
    }
  }
  return out as Pick<TabSnapshot, 'logLines' | 'remotePane' | 'localPane'>;
}

/** Holds a snapshot that arrived from the other window until the tab's views mount and take it. */
export function stageSnapshot(tabId: string, snapshot: TabSnapshot): void {
  staged.set(tabId, {
    terminal: snapshot.terminal,
    logLines: snapshot.logLines,
    remotePane: snapshot.remotePane,
    localPane: snapshot.localPane,
  });
}

/**
 * Hands one staged part to the view that restores it, exactly once. A second mount of the same
 * view - a tile move - must find nothing, or it would write the old screen over live output.
 */
export function takeStagedPart<T = unknown>(tabId: string, part: Part): T | undefined {
  const parts = staged.get(tabId);
  if (!parts || parts[part] === undefined) return undefined;
  const value = parts[part] as T;
  delete parts[part];
  if (Object.values(parts).every((v) => v === undefined)) staged.delete(tabId);
  return value;
}

/**
 * The staged path for one file pane, or `fallback` when the tab brought none. A pane that came
 * back from a move reopens where the user had navigated, not at the connection's home path.
 */
export function takeStagedPath(tabId: string, part: PanePart, fallback = ''): string {
  return takeStagedPart<PanePath>(tabId, part)?.path || fallback;
}
