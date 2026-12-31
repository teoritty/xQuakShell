// The store half of stale-proofing: the send RPC settling means the backend turn is over, so a
// transcript still reporting turnRunning afterwards is closed locally - without inventing rows.
import { get } from 'svelte/store';
import { aiTranscripts, applyAIChatEvent, dropAITranscript, endStaleAIChat } from './aiChatState';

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
console.log('aiChatState.test.ts passed');
