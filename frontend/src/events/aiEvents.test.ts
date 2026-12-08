// The AI events as the app subscribes to them: the chat steps land under the chat id they name, and
// a confirmation is queued by the ask and withdrawn by the closed event - whichever way the wait
// ended, including an answer that arrived from another window.
import { setGateway, setRuntime } from '../backend/context';
import { createFakeGateway } from '../backend/fakeGateway';
import type { RuntimeGateway } from '../backend/gateway';
import { subscribeToEvents } from './subscribe';
import { aiTranscripts, dropAITranscript } from '../stores/aiChatState';
import { pendingAIConfirms, enqueueAIConfirm, type AIConfirmQuestion } from '../stores/aiConfirmState';
import type { AIChatEvent } from '../lib/ai/chatState';
import { get } from 'svelte/store';

function assert(c: boolean, m: string) {
  if (!c) throw new Error(m);
}

const handlers = new Map<string, (data: any) => void>();
const runtime: RuntimeGateway = {
  EventsOn(event: string, cb: (data: any) => void) {
    handlers.set(event, cb);
  },
  BrowserOpenURL() {},
};

setRuntime(runtime);
setGateway(createFakeGateway());
subscribeToEvents();

const chat = (over: Partial<AIChatEvent>) =>
  handlers.get('ai:chat')!({ chatId: 'ai-s1-mine', kind: 'start', ...over });
const ask = (q: Partial<AIConfirmQuestion>) =>
  handlers.get('AIConfirmRequired')!({ requestId: 'ai-req1', sessionId: 's1', tool: 'exec', argsText: '{"command":"rm"}', ...q });
const withdrawn = (requestId: string) => handlers.get('AIConfirmClosed')!({ requestId });

function transcript(chatId: string) {
  return get(aiTranscripts)[chatId];
}

function run() {
  assert(handlers.has('ai:chat'), 'the app subscribes to the chat step stream');
  assert(handlers.has('AIConfirmRequired') && handlers.has('AIConfirmClosed'), 'the app subscribes to the confirmation pair');

  // A step is stored under its own chat id, so two panels open at once cannot read each other's
  // conversation.
  chat({ detail: 'hello' });
  chat({ chatId: 'ai-s2-other', kind: 'start', detail: 'someone else' });
  assert(transcript('ai-s1-mine').rows.length === 1, 'the step lands in the transcript it names');
  assert(transcript('ai-s1-mine').rows[0].detail === 'hello', 'and the other chat did not overwrite it');
  assert(transcript('ai-s2-other').rows[0].detail === 'someone else', 'the other chat keeps its own row');

  // A malformed or unknown step must not invent a transcript.
  chat({ chatId: '', kind: 'start' });
  chat({ chatId: 'ai-s1-mine', kind: '' });
  assert(transcript('ai-s1-mine').rows.length === 1, 'an event without a chat id or a kind is dropped');
  assert(
    get(aiTranscripts)[''] === undefined,
    'an event with no chat id must not open a transcript nobody can name'
  );
  assert(
    Object.keys(get(aiTranscripts)).length === 2,
    'the malformed events stored nothing at all'
  );
  const storeBefore = get(aiTranscripts);
  chat({ chatId: 'ai-s1-mine', kind: 'brandNewKind' });
  assert(
    get(aiTranscripts) === storeBefore,
    'an unknown kind leaves the whole store object alone, so no panel re-renders for it'
  );

  // Queues are per session, deduplicated by request id, and the withdrawal takes the question down
  // once: the answer path and the closed event both run for the same request.
  ask({});
  ask({});
  assert(get(pendingAIConfirms).length === 1, 'the same question twice leaves one dialog');
  ask({ requestId: 'ai-req2', sessionId: 's2' });
  assert(get(pendingAIConfirms).length === 2, 'a question for another session is kept separately');
  withdrawn('ai-req1');
  withdrawn('ai-req1');
  assert(
    get(pendingAIConfirms).length === 1 && get(pendingAIConfirms)[0].requestId === 'ai-req2',
    'the closed event dismisses exactly one question, and dismissing it twice changes nothing'
  );
  withdrawn('');
  assert(get(pendingAIConfirms).length === 1, 'an empty request id withdraws nothing');

  // A question with no session cannot be shown anywhere, so it is not queued at all.
  enqueueAIConfirm({ requestId: 'ai-req3', sessionId: '', tool: 'exec', argsText: '', door: 'chat', targetLabel: '' });
  assert(get(pendingAIConfirms).every((q) => q.requestId !== 'ai-req3'), 'a question with no session is not queued');

  // Dropping a chat forgets it: the id is minted per panel mount and never returns.
  dropAITranscript('ai-s2-other');
  assert(transcript('ai-s2-other') === undefined, 'a closed panel releases its transcript');

  console.log('aiEvents.test.ts passed');
}

run();
