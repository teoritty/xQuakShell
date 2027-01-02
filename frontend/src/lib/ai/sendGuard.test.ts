// The busy guard that covers the gap between the send click and the backend's first event.
// The invariant under test is the one whose absence leaves a chat panel showing "thinking"
// forever: the guard hands over to the event stream at the first word the backend says about
// this chat, and it lets go by itself when the backend says nothing at all - because the RPC
// promise the click awaits can stop resolving entirely (a Go-side panic leaves Wails' callback
// pending forever), and a busy flag tied only to that promise then never comes down.
import assert from 'node:assert/strict';
import { emptyAIChatState, type AIChatState, type AIRow } from './chatState';
import { createSendGuard, realTimers, sendHandedToStream } from './sendGuard';

function row(over: Partial<AIRow>): AIRow {
  return { seq: 1, kind: 'user', tool: '', detail: '', status: '', ...over };
}

// The hand-off predicate: a stream that has opened the turn, or that has grown at all since
// the click (an error row before any start event also speaks for this send), owns busy now.
assert.equal(sendHandedToStream(0, undefined), false, 'no transcript entry yet: nothing has spoken for the send');
assert.equal(sendHandedToStream(0, emptyAIChatState()), false, 'an untouched transcript says nothing about this send');
assert.equal(
  sendHandedToStream(0, { rows: [], turnRunning: true }),
  true,
  'turnRunning is the backend taking ownership',
);
assert.equal(
  sendHandedToStream(0, { rows: [row({ seq: 1, kind: 'error', detail: 'nope' })], turnRunning: false }),
  true,
  'a grown transcript counts even when the turn already ended',
);
assert.equal(
  sendHandedToStream(3, { rows: [row({ seq: 1 }), row({ seq: 2 }), row({ seq: 3 })], turnRunning: false }),
  false,
  'the same rows as the baseline mean the stream has not seen this send yet',
);

// A timer driver the test can fire by hand: the guard's timeout must be observable without
// sleeping, and settle() must be provably clearing it.
interface FakeDriver {
  queued: Array<() => void>;
  fireAll(): void;
  set: (cb: () => void) => ReturnType<typeof setTimeout>;
  clear: (handle: ReturnType<typeof setTimeout>) => void;
}
function fakeDriver(): FakeDriver {
  const queued: Array<() => void> = [];
  return {
    queued,
    fireAll() {
      const due = queued.splice(0, queued.length);
      for (const cb of due) cb();
    },
    set: ((cb: () => void) => {
      queued.push(cb);
      return cb as unknown as ReturnType<typeof setTimeout>;
    }) as FakeDriver['set'],
    clear(handle) {
      const i = queued.indexOf(handle as unknown as () => void);
      if (i >= 0) queued.splice(i, 1);
    },
  };
}

// Hand-off: the first event for the chat moves ownership to the store; the guard is down and
// the timeout will never fire behind it.
{
  let released = 0;
  const d = fakeDriver();
  const guard = createSendGuard(() => released++, d, 5000);
  guard.start(0);
  assert.equal(guard.armed, true, 'start arms the guard');
  assert.equal(guard.handedOff, false, 'a fresh send has not been answered yet');
  guard.observe({ rows: [], turnRunning: true } as AIChatState);
  assert.equal(released, 1, 'the backend opened the turn: the guard steps down');
  assert.equal(guard.armed, false, 'an armed guard that handed over stays down');
  assert.equal(guard.handedOff, true, 'the send is now owned by the event stream');
  d.fireAll();
  assert.equal(released, 1, 'the timeout must be cleared by the hand-off, not fire later');
}

// Silence: with no event ever arriving (the panicked-call case), the timeout releases the
// guard on its own - this is the release that stops "thinking" from outliving the bridge.
{
  let released = 0;
  const d = fakeDriver();
  const guard = createSendGuard(() => released++, d, 5000);
  guard.start(2);
  guard.observe(emptyAIChatState());
  assert.equal(released, 0, 'no event and no timeout: the guard still holds');
  d.fireAll();
  assert.equal(released, 1, 'silence ends the guard: the panel may stop showing a running turn');
  guard.observe({ rows: [], turnRunning: true } as AIChatState);
  assert.equal(released, 1, 'a released guard does not re-arm on late events');
}

// Settle: a normally completing RPC clears the timer, so no release can follow it.
{
  let released = 0;
  const d = fakeDriver();
  const guard = createSendGuard(() => released++, d, 5000);
  guard.start(0);
  guard.settle();
  assert.equal(guard.armed, false, 'settle disarms');
  d.fireAll();
  assert.equal(released, 0, 'the cleared timeout must not fire after a normal send');
  assert.equal(guard.handedOff, false, 'an RPC that resolved with no event ever seen was never delivered');
}

// handedOff is the panel's evidence for telling a slow assistant from an undelivered send: it
// survives settle() (the RPC reads it after resolving) and resets only on the next start().
{
  const d = fakeDriver();
  const guard = createSendGuard(() => undefined, d, 5000);
  guard.start(0);
  guard.observe({ rows: [], turnRunning: true } as AIChatState);
  guard.settle();
  assert.equal(guard.handedOff, true, 'the hand-off verdict must outlive the guard itself');
  guard.start(1);
  assert.equal(guard.handedOff, false, 'a new send starts with a clean verdict');
}

// Regression lock for the webview crash this guard once caused: the default driver must wrap
// the global timer functions, not alias them. Browsers implement setTimeout/clearTimeout as
// methods of window, and calling them through a bare reference ("driver.set(...)") throws
// "TypeError: Illegal invocation" in Chromium - uncaught inside start(), that kills the send
// before the RPC exists and latches the panel busy with no timeout to release it. Node, where
// these tests run, never throws it, so the only defence is pinning the shape.
assert.notEqual(realTimers.set, setTimeout, 'the default set() must be a wrapper, not the raw global');
assert.notEqual(realTimers.clear, clearTimeout, 'the default clear() must be a wrapper, not the raw global');
{
  let fired = false;
  const guard = createSendGuard(() => (fired = true), realTimers, 5);
  guard.start(0);
  guard.observe(emptyAIChatState());
  await new Promise((r) => setTimeout(r, 20));
  assert.equal(fired, true, 'the default driver releases on timeout with real timers');
}

console.log('sendGuard.test.ts passed');
