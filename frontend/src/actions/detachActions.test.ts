// Moving a tab between the main window and a detached one (ADR-024), from the main window's side.
import { get } from 'svelte/store';
import { setGateway } from '../backend/context';
import { createFakeGateway, type FakeGateway } from '../backend/fakeGateway';
import { activeTabId, sessions, lastError } from '../stores/appState';
import { surfaces } from '../stores/surfaceState';
import { localTerminals } from '../stores/localTerminalState';
import { tileLayout } from '../stores/tileLayout';
import { detachedTabIds } from '../stores/detachedTabs';
import { takeStagedPart } from '../terminal/tabSnapshot';
import { focusNextTab } from './tabActions';
import { detachTab, handleTabReturned, openConnectionInWindow, watchDetachedTabs } from './detachActions';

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
  const fake = createFakeGateway();
  fake.program('PrepareDetachTab', undefined);
  fake.program('DetachTab', undefined);
  fake.program('AckDetachedTabReturned', undefined);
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

async function run() {
  await testOpenInWindowDetachesAnOpenSession();
  await testOpenInWindowConnectsFirst();
  await testOpenInWindowGivesUpOnAFailedConnect();
  await testDetachHandsTheTabOver();
  await testDetachTwiceOpensOneWindow();
  await testFailedDetachKeepsTheTab();
  await testReturnBringsTheTabBack();
  await testClosedSessionDropsTheDetachedRecord();
  await testCyclingSkipsDetachedTabs();
  console.log('detachActions.test passed');
}

run().catch((e) => {
  console.error(e);
  process.exit(1);
});
