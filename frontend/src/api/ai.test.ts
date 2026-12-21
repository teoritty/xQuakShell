// The four AI bindings, checked against a fake gateway. Argument ORDER is what these assertions are
// really about: AIResolveConfirm takes (session, request, allow) and the backend refuses an answer
// that names the wrong session, so a swapped pair would read as "nobody asked you" rather than as a
// bug.
import { setGateway } from '../backend/context';
import { createFakeGateway } from '../backend/fakeGateway';
import { lastError } from '../stores/appState';
import {
  AI_CHAT_BUSY_MESSAGE,
  AI_CONFIRM_GONE_MESSAGE,
  cancelAIChatRpc,
  isAIChatCancelledError,
  isAIConfirmGoneMessage,
  listAIChatHistoryRpc,
  loadAIChatHistoryRpc,
  restoreAIChatRpc,
  resolveAIConfirmRpc,
  sendAIMessageRpc,
} from './ai';
import { get } from 'svelte/store';

function assert(c: boolean, m: string) {
  if (!c) throw new Error(m);
}

async function run() {
  let fake = createFakeGateway();
  setGateway(fake);
  lastError.set(null);

  // The send carries the chat id, the target session, the text and the local pane path - in that
  // order, because the backend signature is (chatID, sessionID, text, localRoot). The session is
  // named with a value rather than '' so no reader mistakes an empty target for the contract.
  await sendAIMessageRpc('ai-s1-abc123', 's-1', 'list files', '/home/user/project');
  let call = fake.calls.find((c) => c.method === 'AISendMessage');
  assert(!!call, 'AISendMessage called');
  assert(
    call!.args[0] === 'ai-s1-abc123' && call!.args[1] === 's-1' && call!.args[2] === 'list files' && call!.args[3] === '/home/user/project',
    'AISendMessage gets (chatId, target session, text, localRoot) in that order'
  );
  assert(get(lastError) === null, 'a successful send reports nothing');

  // A busy chat rethrows the backend's sentence without raising a toast: the composer shows it.
  fake = createFakeGateway();
  fake.program('AISendMessage', () => {
    throw new Error(AI_CHAT_BUSY_MESSAGE);
  });
  setGateway(fake);
  lastError.set(null);
  let thrown = '';
  try {
    await sendAIMessageRpc('ai-s1-abc123', '', 'again', '');
  } catch (e) {
    thrown = e instanceof Error ? e.message : String(e);
  }
  assert(thrown === AI_CHAT_BUSY_MESSAGE, 'a busy chat rethrows the backend sentence unchanged');
  assert(get(lastError) === null, 'a failed send is not also reported as a toast');

  // Stop is one call with the chat id, and an idle chat is not an error.
  fake = createFakeGateway();
  setGateway(fake);
  lastError.set(null);
  await cancelAIChatRpc('ai-s1-abc123');
  call = fake.calls.find((c) => c.method === 'AICancelChat');
  assert(!!call && call.args.length === 1 && call.args[0] === 'ai-s1-abc123', 'AICancelChat gets the chat id alone');

  // History comes back as the messages the backend handed over; a missing gateway gives an empty
  // transcript rather than a crash, because a panel is always allowed to ask.
  fake = createFakeGateway();
  fake.program('AIChatHistory', [{ role: 'tool', content: 'full output', toolName: 'exec' }]);
  setGateway(fake);
  const history = await loadAIChatHistoryRpc('ai-s1-abc123');
  assert(history.length === 1 && history[0].content === 'full output', 'AIChatHistory returns the transcript it was given');
  setGateway(null);
  assert((await loadAIChatHistoryRpc('ai-s1-abc123')).length === 0, 'no gateway gives an empty history');

  // The answer names the session the question was asked in, then the request, then the decision.
  fake = createFakeGateway();
  setGateway(fake);
  lastError.set(null);
  await resolveAIConfirmRpc('s1', 'ai-req1', true);
  call = fake.calls.find((c) => c.method === 'AIResolveConfirm');
  assert(
    !!call && call.args[0] === 's1' && call.args[1] === 'ai-req1' && call.args[2] === true,
    'AIResolveConfirm gets (sessionId, requestId, allow) in that order'
  );

  // A request that is already decided is silenced: the dialog it belongs to is gone, and a toast
  // about a decision already made is noise. Any other failure still reports.
  fake = createFakeGateway();
  fake.program('AIResolveConfirm', () => {
    throw new Error(AI_CONFIRM_GONE_MESSAGE);
  });
  setGateway(fake);
  lastError.set(null);
  try {
    await resolveAIConfirmRpc('s1', 'ai-req1', false);
    assert(false, 'a refused answer must rethrow so the caller can still take the dialog down');
  } catch (e) {
    assert(isAIConfirmGoneMessage(e instanceof Error ? e.message : String(e)), 'the refusal is recognisable as already-closed');
  }
  assert(get(lastError) === null, 'an already-closed answer raises no toast');

  fake = createFakeGateway();
  fake.program('AIResolveConfirm', () => {
    throw new Error('AI operations unavailable');
  });
  setGateway(fake);
  lastError.set(null);
  try {
    await resolveAIConfirmRpc('s1', 'ai-req2', true);
  } catch {
    /* reported, not handled here */
  }
  assert(get(lastError) !== null, 'an unexpected answer failure still reports to the user');

  // The sentences these wrappers branch on are the backend's own, so a rename in handlers_ai.go
  // must fail here rather than quietly turn a stop into an error line.
  assert(isAIChatCancelledError(new Error('the message was cancelled')), 'a cancelled send is recognised as a stop');
  assert(!isAIChatCancelledError(new Error(AI_CHAT_BUSY_MESSAGE)), 'a busy chat is not a cancelled send');

  // The history list rethrows with the failure shown only to the dialog: an empty list is a real
  // answer the caller gets from the resolved promise, so rethrowing is what keeps "no chats" and
  // "cannot read chats" from collapsing into the same thing.
  fake = createFakeGateway();
  fake.program('AIChatHistoryList', [{ chatId: 'old-1', sessionId: 's-1', updatedAt: '2026-11-11T10:00:00Z', preview: 'x', messageCount: 2 }]);
  setGateway(fake);
  lastError.set(null);
  assert((await listAIChatHistoryRpc()).length === 1, 'the saved list crosses the bridge');
  fake = createFakeGateway();
  fake.program('AIChatHistoryList', () => {
    throw new Error('the AI operation failed');
  });
  setGateway(fake);
  lastError.set(null);
  let listThrew = false;
  try {
    await listAIChatHistoryRpc();
  } catch {
    listThrew = true;
  }
  assert(listThrew, 'a failed list rethrows rather than masquerading as empty');
  assert(get(lastError) === null, 'and the dialog owns the message, not a toast');

  // Restore rethrows the backend's sentence and stays out of the toast channel; the actions layer
  // decides where it is shown.
  fake = createFakeGateway();
  fake.program('AIRestoreChat', () => {
    throw new Error('that saved chat is no longer in the history');
  });
  setGateway(fake);
  lastError.set(null);
  let restoreThrew = false;
  try {
    await restoreAIChatRpc('c1', 'gone');
  } catch {
    restoreThrew = true;
  }
  assert(restoreThrew, 'a failed restore reaches the caller');
  assert(get(lastError) === null, 'without also raising a toast');
  const restoreCall = fake.calls.find((c) => c.method === 'AIRestoreChat')!;
  assert(restoreCall.args[0] === 'c1' && restoreCall.args[1] === 'gone', 'open chat first, saved chat second - the argument order is the contract');

  console.log('ai.test.ts passed');
}

run().catch((e) => {
  console.error(e);
  process.exit(1);
});
