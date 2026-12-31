// The store half of stale-proofing: the send RPC settling means the backend turn is over, so a
// transcript still reporting turnRunning afterwards is closed locally - without inventing rows.
import { get } from 'svelte/store';
import {
  aiTranscripts,
  applyAIChatEvent,
  dropAITranscript,
  endStaleAIChat,
  ensureAIChatId,
  startNewAIChat,
  adoptAIChatId,
  aiChatIdForSession,
  rehomeAIChatBinding,
} from './aiChatState';
import { aiChatMode } from './aiChatMode';

function assert(c: boolean, m: string) {
  if (!c) throw new Error(m);
}

dropAITranscript('c-stale');
applyAIChatEvent({ chatId: 'c-stale', kind: 'start', detail: 'go' });
applyAIChatEvent({ chatId: 'c-stale', kind: 'thinking', detail: 'half a thought' });
assert(get(aiTranscripts)['c-stale'].turnRunning, 'the store reports a running turn');

endStaleAIChat('c-stale');
const after = get(aiTranscripts)['c-stale'];
assert(!after.turnRunning, 'endStaleAIChat clears turnRunning: the send RPC settled, so the backend turn is over');
assert(after.rows.length === 2 && after.rows[1].kind === 'thinking' && after.rows[1].detail === 'half a thought', 'the rows stay - the watchdog closes the turn, it does not rewrite the transcript');
assert(after.rows[1].status === '', 'a live thinking row does not keep spinning after its turn closed');

endStaleAIChat('c-absent');
assert(!('c-absent' in get(aiTranscripts)), 'closing a chat the store never saw creates nothing');
const untouched = get(aiTranscripts)['c-stale'];
endStaleAIChat('c-stale');
assert(get(aiTranscripts)['c-stale'] === untouched, 'a chat that is not running is left byte-identical: no new store object to re-render');

dropAITranscript('c-stale');
console.log('aiChatState.test.ts passed (stale watchdog)');

// --- mode-aware chat identity ---

aiChatMode.set('follow');
const f1 = ensureAIChatId('s-follow-1');
const f2 = ensureAIChatId('s-follow-2');
assert(f1 !== '' && f1 === f2, 'follow mode: two sessions share the one window chat');
const fNew = startNewAIChat('s-follow-1');
assert(fNew !== f1, 'follow mode New chat mints a fresh window chat, not a per-session one');
assert(aiChatIdForSession('s-follow-9') === fNew, 'and every session now reads the fresh window chat');

aiChatMode.set('per-session');
const pA = ensureAIChatId('s-per-1');
const pB = ensureAIChatId('s-per-2');
assert(pA !== pB, 'per-session mode keeps one chat per session - the pre-existing behaviour');
assert(aiChatIdForSession('s-per-1') === pA, 'aiChatIdForSession reads the current binding without minting');
assert(aiChatIdForSession('s-unbound') === '', 'a session with no chat reports the empty id rather than minting one');

rehomeAIChatBinding('s-per-1', 's-per-reborn');
assert(
  aiChatIdForSession('s-per-reborn') === pA && aiChatIdForSession('s-per-1') === '',
  'rehome moves the binding to the reconnected session id: a reconnect must not orphan the conversation',
);
rehomeAIChatBinding('s-nothing', 's-invented');
assert(aiChatIdForSession('s-invented') === '', 'rehome of an unbound session invents nothing');

aiChatMode.set('follow');
rehomeAIChatBinding('s-follow-1', 's-follow-2');
assert(ensureAIChatId('anything-at-all') === fNew, 'follow mode: rehome is inert, the window chat is the identity');
console.log('aiChatState.test.ts passed (mode-aware identity)');

// --- departed chats and adopted chats are isolated ---

aiChatMode.set('per-session');
const cA = ensureAIChatId('sA');
applyAIChatEvent({ chatId: cA, kind: 'start', detail: 'first' });
adoptAIChatId('sB', cA);
assert(aiChatIdForSession('sB') === cA, 'adoption points another session at the departing conversation');
const adoptedRows = get(aiTranscripts)[cA];
applyAIChatEvent({ chatId: 'chat-of-a-departed-window', kind: 'answer', detail: 'late arrival' });
assert(
  get(aiTranscripts)[cA] === adoptedRows,
  'events for a departed chatId leave the adopted conversation byte-identical: late events cannot corrupt whichever panel now renders',
);
dropAITranscript(cA);
dropAITranscript('chat-of-a-departed-window');
aiChatMode.set('follow');
console.log('aiChatState.test.ts passed (adoption isolation)');
