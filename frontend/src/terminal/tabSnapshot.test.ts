import {
  captureParts,
  registerSnapshotSource,
  stageSnapshot,
  takeStagedPart,
  type TabSnapshot,
} from './tabSnapshot';

function assert(cond: unknown, msg: string): void {
  if (!cond) throw new Error(msg);
}

async function main(): Promise<void> {
  {
    const snap: TabSnapshot = { kind: 'session', tab: { sessionId: 's1' }, terminal: 'T', logLines: [] };
    stageSnapshot('s1', snap);
    assert(takeStagedPart('s1', 'terminal') === 'T', 'a staged part is handed to the first view that asks');
    assert(takeStagedPart('s1', 'terminal') === undefined, 'a part is one-shot: a later remount must not replay it over live output');
    assert(Array.isArray(takeStagedPart('s1', 'logLines')), 'taking one part leaves the others staged');
  }
  {
    assert(takeStagedPart('never', 'terminal') === undefined, 'a tab with nothing staged yields nothing');
  }
  {
    const off = registerSnapshotSource('surf-1', 'logLines', async () => [{ text: 'a', stream: 'stdout' }]);
    const parts = await captureParts('surf-1');
    assert(Array.isArray(parts.logLines) && parts.logLines.length === 1, 'a registered source contributes its part');
    off();
    const after = await captureParts('surf-1');
    assert(after.logLines === undefined, 'an unregistered source no longer contributes');
  }
  {
    registerSnapshotSource('surf-2', 'logLines', async () => {
      throw new Error('view torn down');
    });
    const parts = await captureParts('surf-2');
    assert(parts.logLines === undefined, 'a failing source is skipped; it must not stop the tab from moving');
  }
  console.log('tabSnapshot: all tests passed');
}

void main().catch((e) => {
  console.error(e);
  process.exit(1);
});
