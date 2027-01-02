// The AI events as the app subscribes to them: the chat steps land under the chat id they name, and
// a confirmation is queued by the ask and withdrawn by the closed event - whichever way the wait
// ended, including an answer that arrived from another window.
import { setGateway, setRuntime } from '../backend/context';
import { createFakeGateway } from '../backend/fakeGateway';
import type { RuntimeGateway } from '../backend/gateway';
import { subscribeToEvents } from './subscribe';
import { aiTranscripts, dropAITranscript, ensureAIChatId, startNewAIChat, aiChatIdForSession, currentAIChatBindings } from '../stores/aiChatState';
import { aiHomeOpen, handoverAIHomeTo } from '../stores/aiHomeState';
import { aiChatMode } from '../stores/aiChatMode';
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

  // Dropping a chat releases its rendered rows; the id is still remembered for the session, so
  // this is only ever called when New chat replaces the id, never on panel unmount.
  dropAITranscript('ai-s2-other');
  assert(transcript('ai-s2-other') === undefined, 'a replaced chat releases its transcript');

  // Per-session mode: the chat id is per session, not per mount - collapsing the panel to use
  // the file manager and coming back must land in the same conversation, and only New chat
  // starts a different one. Follow mode (the default) is pinned after the handover block.
  aiChatMode.set('per-session');
  const first = ensureAIChatId('s-9');
  assert(ensureAIChatId('s-9') === first, 'a remounted panel gets the same id back');
  assert(ensureAIChatId('s-10') !== first, 'each session has its own id');
  chat({ chatId: first, kind: 'start', detail: 'hello' });
  assert(!!transcript(first), 'the conversation lives under the session id');
  const next = startNewAIChat('s-9');
  assert(next !== first, 'New chat mints a fresh id');
  assert(transcript(first) === undefined, 'and the old conversation stops rendering');
  assert(ensureAIChatId('s-9') === next, 'the session points at the new id from here on');

  // The home dock door stands with no session binding: the empty key is its id, and the same
  // ensure-returns-the-same-id rule that keeps a session panel from resetting covers it too.
  const home = ensureAIChatId('');
  assert(ensureAIChatId('') === home, 'the window-less dock gets the same id back on remount');
  assert(home !== first && home !== next, 'the home dock id belongs to no session chat');

  // Handover: connecting while the dock is open moves the conversation into the new session's
  // panel - same id, same transcript - and the dock closes. A second session never steals it.
  aiHomeOpen.set(true);
  chat({ chatId: home, kind: 'start', detail: 'asked from the home dock' });
  assert(handoverAIHomeTo('s-11') === true, 'the appearing session takes the open dock over');
  assert(get(aiHomeOpen) === false, 'and the dock closes: the chat moved, it was not copied');
  assert(ensureAIChatId('s-11') === home, 'the session window adopts the home chat id');
  assert(!!transcript(home), 'the conversation continues under the same id');
  assert(handoverAIHomeTo('s-12') === false, 'no later session takes the chat a second time');

  // Follow mode (the default): one conversation per window. Every session and the home dock
  // door read the same chat, and New chat replaces it for the whole window.
  aiChatMode.set('follow');
  const windowChat = ensureAIChatId('s-21');
  assert(ensureAIChatId('s-22') === windowChat, 'follow mode: every session gets the one window chat');
  assert(ensureAIChatId('') === windowChat, 'and the window-less dock door reads that same chat');
  const freshWindow = startNewAIChat('s-21');
  assert(freshWindow !== windowChat, 'follow New chat mints a fresh window chat');
  assert(
    ensureAIChatId('s-22') === freshWindow,
    'the fresh chat replaces the old one for every session, not just the one that asked',
  );
  // The dock→session handover must keep working in follow mode: the window chat simply gains a
  // door. Pinned before the wiring change so a refactor cannot quietly break it.
  aiHomeOpen.set(true);
  assert(handoverAIHomeTo('s-23') === true, 'follow mode: an appearing session still takes over the open dock');
  assert(get(aiHomeOpen) === false, 'and the dock closes in follow mode too');
  assert(aiChatIdForSession('s-23') === freshWindow, 'what is taken over is the unchanged window chat itself');
  // A mode flip is legal exactly when every chat is closed - so the handover's writes must stay
  // invisible to the *other* mode too. A per-session binding seeded in follow mode would surface
  // after a flip as a stale ex-window chat the session never chose, and its transcript rows would
  // permanently mark the session as "owns a chat", disabling adoption for it forever.
  assert(
    !('s-23' in currentAIChatBindings()),
    'follow handover seeds no per-session binding: a later per-session flip must not inherit a stale chat',
  );

  console.log('aiEvents.test.ts passed');
}

run();
