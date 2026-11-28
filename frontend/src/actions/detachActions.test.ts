// Moving a tab between the main window and a detached one (ADR-024), from the main window's side.
import { get } from 'svelte/store';
import { setGateway, setRuntime } from '../backend/context';
import { sftpReadyPaths } from '../events/subscribe';
import { returnDropHover } from '../stores/detachedTabs';
import { createFakeGateway, type FakeGateway } from '../backend/fakeGateway';
import { activeTabId, sessions, lastError } from '../stores/appState';
import { surfaces } from '../stores/surfaceState';
import { localTerminals } from '../stores/localTerminalState';
import { tileLayout } from '../stores/tileLayout';
import { detachedTabIds } from '../stores/detachedTabs';
import { registerSnapshotSource, takeStagedPart } from '../terminal/tabSnapshot';
import { focusNextTab } from './tabActions';
import {
  detachIfDraggedOut,
  detachTab,
  handleTabReturned,
  openConnectionInWindow,
  startDetachedTabs,
  watchDetachedTabs,
} from './detachActions';

function assert(c: unknown, m: string): void {
  if (!c) throw new Error(m);
}

function session(id: string) {
  return { sessionId: id, connectionId: 'c-' + id, connectionName: 'web-' + id, state: 'ready', errorMessage: '' } as any;
}

function laidOut(): string[] {
  return get(tileLayout).tiles.flatMap((t) => t.tabs);
}

function reset(): FakeGateway {
  sessions.set([]);
  surfaces.set([]);
  localTerminals.set([]);
  detachedTabIds.set(new Set());
  activeTabId.set('');
  lastError.set(null);
  sftpReadyPaths.set(new Map());
  const fake = createFakeGateway();
  fake.program('PrepareDetachTab', undefined);
  fake.program('DetachTab', undefined);
  fake.program('AckDetachedTabReturned', undefined);
  fake.program('CancelDetachTab', undefined);
  setGateway(fake);
  return fake;
}

const tick = () => new Promise((r) => setTimeout(r, 0));

async function testDetachHandsTheTabOver() {
  const fake = reset();
  sessions.set([session('s1'), session('s2')]);
  activeTabId.set('s1');
  assert(laidOut().includes('s1'), 'precondition: s1 is in the grid');

  await detachTab('s1');

  const methods = fake.calls.map((c) => c.method);
  assert(methods.indexOf('PrepareDetachTab') >= 0 && methods.indexOf('PrepareDetachTab') < methods.indexOf('DetachTab'),
    'the hub is told to hold output back before the snapshot is taken');
  const req = fake.calls.find((c) => c.method === 'DetachTab')!.args[0] as any;
  assert(req.tabId === 's1' && req.kind === 'session' && req.title === 'web-s1', 'the request names the tab, its kind and title');
  assert(req.snapshot?.tab?.sessionId === 's1', 'the snapshot carries the store record so the window can draw at once');
  assert(!laidOut().includes('s1'), 'a detached tab leaves the grid');
  assert(get(detachedTabIds).has('s1'), 'and is remembered as detached');
  assert(get(sessions).some((s) => s.sessionId === 's1'), 'its session stays known: the tree still shows it connected');
}

async function testDetachTwiceOpensOneWindow() {
  const fake = reset();
  sessions.set([session('s1')]);
  await Promise.all([detachTab('s1'), detachTab('s1')]);
  await detachTab('s1');
  assert(fake.calls.filter((c) => c.method === 'DetachTab').length === 1, 'one window per tab, however often it is asked');
}

async function testFailedDetachKeepsTheTab() {
  const fake = reset();
  fake.program('DetachTab', () => {
    throw new Error('open separate window: boom');
  });
  sessions.set([session('s1')]);
  await detachTab('s1');
  assert(laidOut().includes('s1'), 'a window that failed to open must not take the tab with it');
  assert(!get(detachedTabIds).has('s1'), 'and the tab is not marked detached');
  assert(get(lastError) !== null, 'the failure is shown to the user');
}

async function testReturnBringsTheTabBack() {
  const fake = reset();
  sessions.set([session('s1'), session('s2')]);
  await detachTab('s1');

  await handleTabReturned({ tabId: 's1', snapshot: { kind: 'session', tab: session('s1'), terminal: 'SCREEN' }, dropX: 0, dropY: 0 });
  await tick();

  assert(laidOut().includes('s1'), 'a returned tab is back in the grid');
  assert(!get(detachedTabIds).has('s1'), 'and no longer detached');
  assert(get(activeTabId) === 's1', 'and focused, since the user just brought it back');
  assert(takeStagedPart('s1', 'terminal') === 'SCREEN', 'its screen is staged for the terminal that mounts');
  assert(fake.calls.some((c) => c.method === 'AckDetachedTabReturned' && c.args[0] === 's1'),
    'the hub is told the tab arrived, so the output held meanwhile follows');
}

async function testDetachCarriesSftpReadiness() {
  const fake = reset();
  sessions.set([session('s1')]);
  sftpReadyPaths.set(new Map([['s1', '/srv/app']]));
  await detachTab('s1');
  const req = fake.calls.find((c) => c.method === 'DetachTab')!.args[0] as any;
  assert(req.snapshot?.sftpReadyPath === '/srv/app',
    'SFTPReady is a one-shot event, so a window opened later can never recover the file pane from it; ' +
    'the snapshot must carry the latched ready path or the pane waits on "Connecting sftp" forever');
}

async function testReturnRelatchesSftpReadiness() {
  const fake = reset();
  sessions.set([session('s1')]);
  sftpReadyPaths.set(new Map([['s1', '/srv/app']]));
  await detachTab('s1');
  const req = fake.calls.find((c) => c.method === 'DetachTab')!.args[0] as any;
  sftpReadyPaths.set(new Map());
  await handleTabReturned({ tabId: 's1', snapshot: { kind: 'session', tab: session('s1'), sftpReadyPath: req.snapshot.sftpReadyPath }, dropX: 0, dropY: 0 });
  assert(get(sftpReadyPaths).get('s1') === '/srv/app',
    'the snapshot is self-contained: the receiving window restores SFTP readiness from it, not from its own memory of an event that fired elsewhere or earlier');
}

async function testDetachCarriesPanePaths() {
  const fake = reset();
  sessions.set([session('s1')]);
  const off = registerSnapshotSource('s1', 'remotePane', async () => ({ path: '/srv/app' }));
  await detachTab('s1');
  off();
  const req = fake.calls.find((c) => c.method === 'DetachTab')!.args[0] as any;
  assert(req.snapshot?.remotePane?.path === '/srv/app',
    'the file pane reopens in the new window where the user navigated, not back on the connection home');
}

async function testReturnStagesPanePaths() {
  const fake = reset();
  sessions.set([session('s1')]);
  await detachTab('s1');
  await handleTabReturned({ tabId: 's1', snapshot: { kind: 'session', tab: session('s1'), remotePane: { path: '/srv/app' } }, dropX: 0, dropY: 0 });
  assert((takeStagedPart('s1', 'remotePane') as any)?.path === '/srv/app',
    'a returning tab stages its pane path for the pane remounting in this window');
}

async function testClosedSessionDropsTheDetachedRecord() {
  reset();
  const stop = watchDetachedTabs();
  sessions.set([session('s1')]);
  await detachTab('s1');
  sessions.set([]); // the remote end closed while the tab was in another window
  await tick();
  stop();
  assert(!get(detachedTabIds).has('s1'), 'a tab whose session ended is forgotten, not kept as a ghost');
}

async function testCyclingSkipsDetachedTabs() {
  reset();
  sessions.set([session('s1'), session('s2'), session('s3')]);
  activeTabId.set('s1');
  await detachTab('s2');
  activeTabId.set('s1');
  focusNextTab();
  assert(get(activeTabId) === 's3', `Ctrl+Tab went to ${get(activeTabId)}, want s3; a tab in another window is not in this window's cycle`);
}

async function testOpenInWindowDetachesAnOpenSession() {
  const fake = reset();
  sessions.set([{ ...session('s1'), connectionId: 'conn-1' }]);
  await openConnectionInWindow('conn-1');
  assert(!fake.calls.some((c) => c.method === 'OpenSession'), 'an already open connection is moved, not opened twice');
  assert(get(detachedTabIds).has('s1'), 'its session goes to the new window');
}

async function testOpenInWindowConnectsFirst() {
  const fake = reset();
  fake.program('OpenSession', 's9');
  const done = openConnectionInWindow('conn-9');
  await tick();
  assert(get(sessions).some((s) => s.sessionId === 's9'), 'a closed connection is opened first');
  assert(!fake.calls.some((c) => c.method === 'DetachTab'), 'nothing moves while it is still connecting');
  sessions.update((l) => l.map((s) => (s.sessionId === 's9' ? { ...s, state: 'ready' } : s)));
  await done;
  assert(get(detachedTabIds).has('s9'), 'once ready, the new session moves to its own window');
}

async function testOpenInWindowGivesUpOnAFailedConnect() {
  const fake = reset();
  fake.program('OpenSession', 's8');
  const done = openConnectionInWindow('conn-8');
  await tick();
  sessions.update((l) => l.map((s) => (s.sessionId === 's8' ? { ...s, state: 'error', errorMessage: 'refused' } : s)));
  await done;
  assert(!fake.calls.some((c) => c.method === 'DetachTab'),
    'a connection that failed stays in the main window, where its error and reconnect controls are');
}

async function testDragOutsideDetachesAtThePointer() {
  const fake = reset();
  fake.program('DetachDropPoint', { x: 2400, y: 300, outside: true });
  sessions.set([session('s1')]);
  await detachIfDraggedOut('s1');
  const req = fake.calls.find((c) => c.method === 'DetachTab')?.args[0] as any;
  assert(req && req.x > 2000 && req.y > 0 && req.y <= 300, 'a tab dropped beside the window opens there, under the pointer');
}

async function testDragInsideIsAnOrdinaryMove() {
  const fake = reset();
  fake.program('DetachDropPoint', { x: 400, y: 300, outside: false });
  sessions.set([session('s1')]);
  await detachIfDraggedOut('s1');
  assert(!fake.calls.some((c) => c.method === 'PrepareDetachTab'), 'a drag cancelled over the window must not detach anything');
}

async function testDragOverLightsTheWindowUntilReturn() {
  reset();
  const handlers = new Map<string, (d: any) => void>();
  setRuntime({ EventsOn: (name: string, cb: (d: any) => void) => void handlers.set(name, cb), BrowserOpenURL: () => {} });
  const stop = startDetachedTabs();
  handlers.get('DetachedDragHover')?.({ inside: true });
  assert(get(returnDropHover) === true, 'a detached window dragged over this one lights it up');
  handlers.get('DetachedDragHover')?.({ inside: false });
  assert(get(returnDropHover) === false, 'and dims it once it leaves');
  handlers.get('DetachedDragHover')?.({ inside: true });
  await handleTabReturned({ tabId: 'gone', snapshot: null, dropX: 0, dropY: 0 });
  assert(get(returnDropHover) === false, 'a returned tab clears the highlight even if the leave event never came');
  stop();
  setRuntime(null);
}

async function testFailedDetachReleasesThePreparation() {
  const fake = reset();
  fake.program('DetachTab', () => {
    throw new Error('the separate window could not be opened');
  });
  sessions.set([session('s1')]);
  await detachTab('s1');
  assert(fake.calls.some((c) => c.method === 'CancelDetachTab' && c.args[0] === 's1'),
    'a detach that failed after Prepare must give the held output back, or the terminal freezes');
}

async function testReturnOfAnEndedTabKeepsFocus() {
  const fake = reset();
  sessions.set([session('s2')]);
  activeTabId.set('s2');
  await handleTabReturned({ tabId: 'gone', snapshot: { kind: 'session', tab: {} }, dropX: 0, dropY: 0 });
  assert(get(activeTabId) === 's2', 'a tab whose session ended while away must not take focus from a live one');
  assert(fake.calls.some((c) => c.method === 'AckDetachedTabReturned' && c.args[0] === 'gone'),
    'the hub is still told, so it stops holding output for that id');
}

async function testDropOnAMonitorLeftOfThePrimary() {
  const fake = reset();
  fake.program('DetachDropPoint', { x: -1600, y: -200, outside: true });
  sessions.set([session('s1')]);
  await detachIfDraggedOut('s1');
  const req = fake.calls.find((c) => c.method === 'DetachTab')?.args[0] as any;
  assert(req && req.x < -1000 && req.y < 0, `window placed at (${req?.x},${req?.y}); a monitor left of or above the primary has negative coordinates`);
}

async function run() {
  await testFailedDetachReleasesThePreparation();
  await testReturnOfAnEndedTabKeepsFocus();
  await testDropOnAMonitorLeftOfThePrimary();
  await testDragOverLightsTheWindowUntilReturn();
  await testDragOutsideDetachesAtThePointer();
  await testDragInsideIsAnOrdinaryMove();
  await testOpenInWindowDetachesAnOpenSession();
  await testOpenInWindowConnectsFirst();
  await testOpenInWindowGivesUpOnAFailedConnect();
  await testDetachHandsTheTabOver();
  await testDetachTwiceOpensOneWindow();
  await testFailedDetachKeepsTheTab();
  await testReturnBringsTheTabBack();
  await testDetachCarriesSftpReadiness();
  await testReturnRelatchesSftpReadiness();
  await testDetachCarriesPanePaths();
  await testReturnStagesPanePaths();
  await testClosedSessionDropsTheDetachedRecord();
  await testCyclingSkipsDetachedTabs();
  console.log('detachActions.test passed');
}

run().catch((e) => {
  console.error(e);
  process.exit(1);
});
