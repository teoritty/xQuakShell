import { LogBuffer } from './buffer';
import { registerLogSnapshot, restoreLogLines, MAX_SNAPSHOT_LOG_LINES } from './snapshot';
import { captureParts, stageSnapshot } from '../terminal/tabSnapshot';

function assert(cond: unknown, msg: string): void {
  if (!cond) throw new Error(msg);
}

async function main(): Promise<void> {
  {
    const source = new LogBuffer();
    source.append(new TextEncoder().encode('one\ntwo\n'), 'stdout');
    source.append(new TextEncoder().encode('boom\n'), 'stderr');
    const off = registerLogSnapshot('surf-1', source);
    const parts = await captureParts('surf-1');
    off();
    const got = parts.logLines ?? [];
    assert(got.length === 3, `captured ${got.length} lines, want 3`);
    assert(got[2].text === 'boom' && got[2].stream === 'stderr', 'stderr lines keep their stream, which decides their colour');

    stageSnapshot('surf-1', { kind: 'surface', tab: {}, logLines: got });
    const target = new LogBuffer();
    restoreLogLines('surf-1', target);
    const restored = target.snapshot();
    assert(restored.length === 3 && restored[0].text === 'one' && restored[2].stream === 'stderr',
      'the other window shows the same lines, in order, with their streams');
  }
  {
    const source = new LogBuffer();
    const many = Array.from({ length: MAX_SNAPSHOT_LOG_LINES + 10 }, (_, i) => `l${i}`).join('\n') + '\n';
    source.append(new TextEncoder().encode(many), 'stdout');
    const off = registerLogSnapshot('surf-2', source);
    const parts = await captureParts('surf-2');
    off();
    const got = parts.logLines ?? [];
    assert(got.length === MAX_SNAPSHOT_LOG_LINES, 'the snapshot is capped so a chatty log cannot exceed a pipe frame');
    assert(got[got.length - 1].text === `l${MAX_SNAPSHOT_LOG_LINES + 9}`, 'the cap keeps the newest lines');
  }
  {
    const target = new LogBuffer();
    restoreLogLines('nothing-staged', target);
    assert(target.snapshot().length === 0, 'restoring with nothing staged leaves the buffer empty');
  }
  console.log('logSurface snapshot: all tests passed');
}

void main().catch((e) => {
  console.error(e);
  process.exit(1);
});
