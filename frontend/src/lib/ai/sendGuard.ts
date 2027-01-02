// The panel-side guard for one sent message, from the click until the backend's event stream
// takes over. It exists because the backend's `start` event arrives a beat after the RPC call
// begins, and in that gap a second click could otherwise queue onto a chat about to be busy.
//
// What it must never become is the last thing holding the panel busy. The RPC promise the send
// awaits is not guaranteed to ever settle: Wails recovers a Go-side panic in a bound call by
// handing the frontend an empty callback message, which its own runtime throws on before the
// pending promise is completed - the promise, and with it any flag waiting on it, then dangles
// forever, "thinking" spins for a turn that already died, and Stop cannot take it down because
// the backend's terminal event only clears the store's flag. So the guard answers to the event
// stream, not to the promise: it steps down at the first word the backend says about this chat,
// and by timeout when the backend says nothing at all.

import { type AIChatState } from './chatState';

/** How long the guard survives without a single event for its chat. The backend opens a send
 * with `start`, or refuses it with an error event, synchronously at the top of the call - five
 * seconds of silence means that send is already dead however its RPC eventually resolves. */
export const SEND_GUARD_TIMEOUT_MS = 5000;

/** True when the event stream has taken ownership of the guarded send: this chat's transcript
 * reports a running turn, or has grown since the click (an early error row also speaks for it). */
export function sendHandedToStream(baselineRows: number, state: AIChatState | undefined): boolean {
  return state !== undefined && (state.turnRunning || state.rows.length > baselineRows);
}

export interface SendGuard {
  start(rowsAtClick: number): void;
  observe(state: AIChatState | undefined): void;
  settle(): void;
  readonly armed: boolean;
  /** True once this send's events have spoken for it. Survives settle() and disarm() on
   * purpose: the panel consults it after the RPC finally resolves to tell "the backend
   * answered" from "the RPC resolved but nothing was ever delivered" - the silent case of
   * callBackend's missing-bridge fallback, which must not look like a slow assistant. */
  readonly handedOff: boolean;
}

type TimerHandle = ReturnType<typeof setTimeout>;

export interface TimerDriver {
  set(cb: () => void, ms: number): TimerHandle;
  clear(handle: TimerHandle): void;
}

// The defaults wrap setTimeout/clearTimeout rather than alias them: in the browser they
// are WebIDL methods of window, and calling one through a bare reference throws
// "TypeError: Illegal invocation" - which, inside start(), would kill the send before the
// RPC is ever issued and leave the panel busy with no timeout to release it. Node (where the
// pure tests run) never throws this, so the regression lives only in the webview; the shape
// itself is locked by sendGuard.test.ts.
export const realTimers: TimerDriver = {
  set: (cb, ms) => setTimeout(cb, ms),
  clear: (handle) => clearTimeout(handle),
};

/** Builds one guard. `release` clears the panel's own busy flag; the store's `turnRunning`
 * keeps showing the turn for exactly as long as the backend claims to be running it, so
 * stepping down here can never hide live work. The timer driver is injectable so the
 * timeout release is testable without sleeping. */
export function createSendGuard(
  release: () => void,
  driver: TimerDriver = realTimers,
  timeoutMs: number = SEND_GUARD_TIMEOUT_MS,
): SendGuard {
  let armed = false;
  let handedOff = false;
  let baselineRows = 0;
  let handle: TimerHandle | undefined;

  function disarm() {
    if (handle !== undefined) driver.clear(handle);
    handle = undefined;
    armed = false;
  }

  return {
    get armed() {
      return armed;
    },
    get handedOff() {
      return handedOff;
    },
    start(rowsAtClick: number) {
      armed = true;
      handedOff = false;
      baselineRows = rowsAtClick;
      handle = driver.set(() => {
        disarm();
        release();
      }, timeoutMs);
    },
    observe(state: AIChatState | undefined) {
      if (!armed) return;
      if (sendHandedToStream(baselineRows, state)) {
        handedOff = true;
        disarm();
        release();
      }
    },
    settle() {
      disarm();
    },
  };
}
