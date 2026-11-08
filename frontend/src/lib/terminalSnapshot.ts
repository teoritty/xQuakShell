// Writes a pooled terminal out for another window, and reads one back in (ADR-024).
//
// The pool, not the mounted component, is the source: the xterm instance lives there for as long
// as its session does, so a tab can be moved even while it is the hidden one in its tile.
import type { Terminal } from '@xterm/xterm';
import { SerializeAddon } from '@xterm/addon-serialize';
import { getPooledTerminal } from './terminalPool';
import { takeStagedPart } from '../terminal/tabSnapshot';

/** Rows of scrollback carried across. Equal to the terminal's own scrollback, so nothing the user
 * could scroll to is cut. */
export const SNAPSHOT_SCROLLBACK = 5000;

export async function serializeTerminal(id: string): Promise<string | undefined> {
  const pooled = getPooledTerminal(id);
  if (!pooled) return undefined;
  // xterm parses writes asynchronously; an empty write's callback runs once everything before it
  // is on screen, so the snapshot cannot miss output that already arrived.
  await new Promise<void>((resolve) => pooled.term.write('', resolve));
  const addon = new SerializeAddon();
  pooled.term.loadAddon(addon);
  try {
    return addon.serialize({ scrollback: SNAPSHOT_SCROLLBACK });
  } finally {
    addon.dispose();
  }
}

/** Replays a staged snapshot into a freshly created terminal, before any live output reaches it. */
export function restoreTerminalSnapshot(id: string, term: Terminal): void {
  const serialized = takeStagedPart<string>(id, 'terminal');
  if (serialized) term.write(serialized);
}
