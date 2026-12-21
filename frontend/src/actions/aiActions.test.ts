// What the panel can learn back from an AI action: the sentence to show inline, the silence that
// means the user stopped the turn themselves, and the dialog that must go down even when the backend
// says somebody else already answered.
import { get } from 'svelte/store';
import { setGateway } from '../backend/context';
import { createFakeGateway } from '../backend/fakeGateway';
import { lastError } from '../stores/appState';
import { enqueueAIConfirm, pendingAIConfirms } from '../stores/aiConfirmState';
import { AI_CHAT_BUSY_MESSAGE, AI_CONFIRM_GONE_MESSAGE } from '../api/ai';
import { aiTranscripts } from '../stores/aiChatState';
import {
  aiFeatureEnabled,
  answerAIConfirm,
  listAIChats,
  refreshAIFeatureEnabled,
  restoreAIChat,
  sendAIChat,
} from './aiActions';

function assert(c: boolean, m: string) {
  if (!c) throw new Error(m);
}

async function run() {
  // The master switch is read from the vault each time, so turning AI on in Settings lights the
  // panel button without an application restart.
  let fake = createFakeGateway();
  fake.program('GetSettings', { aiEnabled: true });
  setGateway(fake);
  lastError.set(null);
  assert((await refreshAIFeatureEnabled()) === true, 'an enabled feature reports enabled');
  assert(get(aiFeatureEnabled) === true, 'and the store the header button reads agrees');

  fake = createFakeGateway();
  fake.program('GetSettings', () => {
    throw new Error('vault is locked');
  });
  setGateway(fake);
  lastError.set(null);
  assert((await refreshAIFeatureEnabled()) === false, 'settings we cannot read leave the button hidden');
  assert(get(aiFeatureEnabled) === false, 'a failed read does not leave a stale true behind');

  // A successful send answers with nothing to show.
  fake = createFakeGateway();
  setGateway(fake);
  lastError.set(null);
  assert((await sendAIChat('ai-s1-abc', 's-1', 'ls', '/tmp')) === '', 'a good send shows no error line');
  const send = fake.calls.find((c) => c.method === 'AISendMessage')!;
  // The panel's own session is what authorises the chat at the backend's scope check: an empty
  // target there is refused as "no target named" whatever the chat-scope setting says.
  assert(send.args[1] === 's-1', 'the bound session travels as the target session');
  assert(send.args[3] === '/tmp', 'the local pane path travels with the message');

  // A busy chat comes back as the backend's own sentence, which the composer renders next to the
  // Send button - not as a rewritten "something went wrong".
  fake = createFakeGateway();
  fake.program('AISendMessage', () => {
    throw new Error(AI_CHAT_BUSY_MESSAGE);
  });
  setGateway(fake);
  lastError.set(null);
  assert((await sendAIChat('ai-s1-abc', 's-1', 'ls', '')) === AI_CHAT_BUSY_MESSAGE, 'the busy sentence reaches the composer unchanged');
  assert(get(lastError) === null, 'the busy sentence is not also raised as a toast');

  // Stopping the turn is not a failure, so the composer must not light up over it.
  fake = createFakeGateway();
  fake.program('AISendMessage', () => {
    throw new Error('the message was cancelled');
  });
  setGateway(fake);
  lastError.set(null);
  assert((await sendAIChat('ai-s1-abc', 's-1', 'ls', '')) === '', 'a cancelled send shows no error');

  // An answer that reached a request somebody else already answered still takes the dialog down:
  // the decision is made, and a dialog left standing can be approved by whoever finds it.
  fake = createFakeGateway();
  fake.program('AIResolveConfirm', () => {
    throw new Error(AI_CONFIRM_GONE_MESSAGE);
  });
  setGateway(fake);
  lastError.set(null);
  enqueueAIConfirm({ requestId: 'ai-req1', sessionId: 's1', tool: 'exec', argsText: '{}', door: 'chat', targetLabel: '' });
  await answerAIConfirm('s1', 'ai-req1', false);
  assert(get(pendingAIConfirms).length === 0, 'a stale answer still dismisses the dialog');
  assert(get(lastError) === null, 'a stale answer is not reported as a failure');

  // The history dialog reads the saved list fresh each time it opens; an empty history is a real
  // answer, and a failed read is the dialog's own error line, never a toast competing with it.
  fake = createFakeGateway();
  fake.program('AIChatHistoryList', [{ chatId: 'old-1', sessionId: 's-1', updatedAt: '2026-11-11T10:00:00Z', preview: 'older chat', messageCount: 2 }]);
  setGateway(fake);
  lastError.set(null);
  assert((await listAIChats()).length === 1, 'the saved conversations reach the dialog');
  fake = createFakeGateway();
  fake.program('AIChatHistoryList', () => {
    throw new Error('chat history storage is unavailable');
  });
  setGateway(fake);
  lastError.set(null);
  let listFailed = false;
  try {
    await listAIChats();
  } catch {
    listFailed = true;
  }
  assert(listFailed, 'a failed list rethrows so the dialog can name the failure');
  assert(get(lastError) === null, 'and it is shown in the dialog, not as a toast');

  // A restore that lands repoints the panel at the saved transcript - read back from the backend,
  // because the summary row is one line and the next send replays the whole pairing.
  fake = createFakeGateway();
  fake.program('AIChatHistory', [
    { role: 'user', content: 'what files are here' },
    { role: 'assistant', content: '', toolCalls: [{ id: 'id_a', name: 'exec', argsJson: '{"command":"ls"}' }] },
    { role: 'tool', content: 'afile', toolCallId: 'id_a', toolName: 'exec' },
    { role: 'assistant', content: 'one file' },
  ]);
  setGateway(fake);
  lastError.set(null);
  assert((await restoreAIChat('c-open', 'old-1')) === '', 'a successful restore shows no error line');
  const restored = get(aiTranscripts)['c-open'];
  assert(!!restored, 'the panel has a transcript for the open chat after restore');
  assert(
    restored.rows.length === 3 && restored.rows[0].kind === 'user' && restored.rows[1].kind === 'tool' && restored.rows[1].detail === 'afile' && restored.rows[2].kind === 'answer',
    `restored rows render user, the answered tool row and the answer, got ${JSON.stringify(restored.rows.map((r) => [r.kind, r.detail]))}`,
  );
  assert(restored.turnRunning === false, 'a restored conversation is not a running turn');

  // A vanished saved chat answers with the backend's sentence in the dialog, silently as far as
  // the toast goes.
  fake = createFakeGateway();
  fake.program('AIRestoreChat', () => {
    throw new Error('that saved chat is no longer in the history');
  });
  setGateway(fake);
  lastError.set(null);
  assert(
    (await restoreAIChat('c-open', 'gone')).includes('no longer in the history'),
    'the gone-chat sentence reaches the dialog unchanged',
  );
  assert(get(lastError) === null, 'a failed restore is not also raised as a toast');

  console.log('aiActions.test.ts passed');
}

run().catch((e) => {
  console.error(e);
  process.exit(1);
});
