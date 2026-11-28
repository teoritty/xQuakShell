// A log surface's lines, carried with its tab to another window (ADR-024).
import type { LogBuffer } from './buffer';
import { registerSnapshotSource, takeStagedPart, type SnapshotLogLine } from '../terminal/tabSnapshot';

/**
 * Lines carried across. The whole snapshot travels in one pipe frame (16 MiB), and the buffer
 * itself may hold 8 MiB; the newest lines are the ones a user moving the tab is looking at.
 */
export const MAX_SNAPSHOT_LOG_LINES = 5000;

export function registerLogSnapshot(surfaceId: string, buffer: LogBuffer): () => void {
  return registerSnapshotSource(surfaceId, 'logLines', async () => {
    buffer.flush();
    return buffer
      .snapshot()
      .slice(-MAX_SNAPSHOT_LOG_LINES)
      .map((l): SnapshotLogLine => ({ text: l.text, stream: l.stream }));
  });
}

export function restoreLogLines(surfaceId: string, buffer: LogBuffer): void {
  const lines = takeStagedPart<SnapshotLogLine[]>(surfaceId, 'logLines');
  if (!lines) return;
  const enc = new TextEncoder();
  for (const line of lines) buffer.append(enc.encode(line.text + '\n'), line.stream);
}
