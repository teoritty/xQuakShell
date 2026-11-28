// A detached window's own side (ADR-024): booting on the tab it was handed, answering the main
// process's snapshot requests, and closing when its tab is gone.
import { get } from 'svelte/store';
import { setGateway } from '../backend/context';
import { createFakeGateway } from '../backend/fakeGateway';
import { setDetachedControls, type DetachedWindowControls } from '../backend/detachedContext';
import { sessions, activeTabId, lastError, vaultUnlocked } from '../stores/appState';
import { sftpReadyPaths } from '../events/subscribe';
import { surfaces } from '../stores/surfaceState';
import { localTerminals } from '../stores/localTerminalState';
import { takeStagedPart } from '../terminal/tabSnapshot';
import {
  answerSnapshotRequest,
  bootDetachedWindow,
  disconnectAndClose,
  returnToMain,
  watchActivity,
  watchOwnTab,
} from './detachedWindowActions';

function assert(c: unknown, m: string): void {
  if (!c) throw new Error(m);
}

function session(id: string) {
  return { sessionId: id, connectionId: 'c-' + id, connectionName: id, state: 'ready', errorMessage: '' } as any;
}

function fakeControls(init: unknown) {
  const calls: { method: string; args: unknown[] }[] = [];
  const rec = (method: string) => async (...args: unknown[]) => {
    calls.push({ method, args });
  };
  const controls: DetachedWindowControls = {
    Init: async () => init as any,
    Ready: rec('Ready'),
    ReturnToMain: rec('ReturnToMain'),
    SendSnapshot: rec('SendSnapshot'),
    CloseWindow: rec('CloseWindow'),
  };
  return { controls, calls };
}

function reset() {
  sessions.set([]);
  surfaces.set([]);
  localTerminals.set([]);
  activeTabId.set('');
  lastError.set(null);
  vaultUnlocked.set(false);
  sftpReadyPaths.set(new Map());
  const fake = createFakeGateway();
  fake.program('CloseSession', undefined);
  setGateway(fake);
  return fake;
}

const tick = () => new Promise((r) => setTimeout(r, 0));

async function testBootShowsTheTabItWasHanded() {
  reset();
  const { controls } = fakeControls({
    tabId: 's1',
    kind: 'session',
    title: 'web',
    snapshot: { kind: 'session', tab: session('s1'), terminal: 'SCREEN' },
  });
  setDetachedControls(controls);
  const tab = await bootDetachedWindow();
  assert(tab?.tabId === 's1' && tab.kind === 'session', 'boot reports the tab it was given');
  assert(get(sessions).some((s) => s.sessionId === 's1'), 'the tab record is seeded, so the view draws before any event');
  assert(get(activeTabId) === 's1', 'the tab is the active one, so its terminal takes focus');
  assert(takeStagedPart('s1', 'terminal') === 'SCREEN', 'the screen it had is staged for its terminal');
  assert(get(vaultUnlocked) === true,
    'a window is only ever opened from an unlocked vault; starting "locked" would cover the tab for good');
}

async function testBootRelatchesSftpReadiness() {
  reset();
  const { controls } = fakeControls({
    tabId: 's1',
    kind: 'session',
    title: 'web',
    snapshot: { kind: 'session', tab: session('s1'), terminal: 'SCREEN', sftpReadyPath: '/home/user' },
  });
  setDetachedControls(controls);
  await bootDetachedWindow();
  assert(get(sftpReadyPaths).get('s1') === '/home/user',
    'SFTPReady is a one-shot broadcast that fired before this window existed; without the path the snapshot ' +
    'carries, the FilePaneHeader of this window never leaves "Connecting sftp"');
}

async function testBootWithoutATabReturnsNull() {
  reset();
  const { controls } = fakeControls({ tabId: '', kind: 'session', title: '', snapshot: null });
  setDetachedControls(controls);
  assert((await bootDetachedWindow()) === null, 'a window handed nothing has nothing to show');
}

async function testSnapshotRequestIsAnswered() {
  reset();
  sessions.set([session('s1')]);
  const { controls, calls } = fakeControls({});
  setDetachedControls(controls);
  await answerSnapshotRequest('s1');
  const sent = calls.find((c) => c.method === 'SendSnapshot');
  assert((sent?.args[0] as any)?.tab?.sessionId === 's1', 'the main process gets the tab back with its record');
}

async function testReturnAsksTheMainProcess() {
  reset();
  const { controls, calls } = fakeControls({});
  setDetachedControls(controls);
  await returnToMain({ x: 300, y: 200 });
  const r = calls.find((c) => c.method === 'ReturnToMain');
  assert(r && r.args[0] === 300 && r.args[1] === 200, 'the drop point travels with the return');
}

async function testDisconnectClosesTheSessionThenTheWindow() {
  const fake = reset();
  sessions.set([session('s1')]);
  const { controls, calls } = fakeControls({});
  setDetachedControls(controls);
  await disconnectAndClose('s1');
  assert(fake.calls.some((c) => c.method === 'CloseSession' && c.args[0] === 's1'), 'Disconnect closes the session in the main process');
  assert(calls.some((c) => c.method === 'CloseWindow'), 'and then the window, without asking again');
}

async function testWindowClosesWhenItsTabEnds() {
  reset();
  sessions.set([session('s1'), session('s2')]);
  const { controls, calls } = fakeControls({});
  setDetachedControls(controls);
  const stop = watchOwnTab('s1');
  sessions.set([session('s2')]); // another session's state change must not close this window
  sessions.set([]);
  await tick();
  stop();
  assert(calls.filter((c) => c.method === 'CloseWindow').length === 1, 'a window whose tab ended closes, once');
}

async function testWindowStaysWhileItsTabLives() {
  reset();
  sessions.set([session('s1')]);
  const { controls, calls } = fakeControls({});
  setDetachedControls(controls);
  const stop = watchOwnTab('s1');
  sessions.set([session('s1'), session('s9')]);
  await tick();
  stop();
  assert(!calls.some((c) => c.method === 'CloseWindow'), 'unrelated store changes must not close the window');
}

async function testActivityInTheWindowKeepsTheVaultUnlocked() {
  const fake = reset();
  fake.program('ReportActivity', undefined);
  const target = new EventTarget();
  let now = 1_000;
  const stop = watchActivity(target, () => now);
  target.dispatchEvent(new Event('keydown'));
  target.dispatchEvent(new Event('keydown'));
  now += 10_000;
  target.dispatchEvent(new Event('click'));
  stop();
  target.dispatchEvent(new Event('keydown'));
  const n = fake.calls.filter((c) => c.method === 'ReportActivity').length;
  assert(n === 2, `ReportActivity called ${n} times, want 2: typing in a detached window is activity for the idle lock, ` +
    'reported at most every few seconds rather than per keystroke');
}

async function run() {
  await testActivityInTheWindowKeepsTheVaultUnlocked();
  await testBootShowsTheTabItWasHanded();
  await testBootRelatchesSftpReadiness();
  await testBootWithoutATabReturnsNull();
  await testSnapshotRequestIsAnswered();
  await testReturnAsksTheMainProcess();
  await testDisconnectClosesTheSessionThenTheWindow();
  await testWindowClosesWhenItsTabEnds();
  await testWindowStaysWhileItsTabLives();
  console.log('detachedWindowActions.test passed');
}

run().catch((e) => {
  console.error(e);
  process.exit(1);
});
