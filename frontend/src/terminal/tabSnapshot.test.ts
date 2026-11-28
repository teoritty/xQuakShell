import {
  captureParts,
  registerSnapshotSource,
  stageSnapshot,
  takeStagedPart,
  takeStagedPath,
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
  {
    registerSnapshotSource('pane-1', 'remotePane', async () => ({ path: '/srv/app' }));
    registerSnapshotSource('pane-1', 'localPane', async () => ({ path: 'C:\\tmp' }));
    const parts = await captureParts('pane-1');
    assert(parts.remotePane?.path === '/srv/app', 'the remote pane publishes where it stands, so a moved tab reopens there');
    assert(parts.localPane?.path === 'C:\\tmp', 'and so does the local pane');
    stageSnapshot('pane-1', { kind: 'session', tab: {}, remotePane: parts.remotePane, localPane: parts.localPane });
    assert(takeStagedPath('pane-1', 'remotePane', '/home') === '/srv/app', 'a pane mounting in the receiving window takes the path the tab carried');
    assert(takeStagedPath('pane-1', 'remotePane', '/home') === '/home', 'the pane path is one-shot: a later remount must not replay it over live navigation');
    assert(takeStagedPath('pane-never', 'localPane', 'C:\\Users\\x') === 'C:\\Users\\x', 'nothing staged means the pane keeps its own fallback');
  }
  console.log('tabSnapshot: all tests passed');
}

void main().catch((e) => {
  console.error(e);
  process.exit(1);
});
