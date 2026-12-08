<!-- The chat door for one session: it owns the chat id, the transcript slice that id selects, and
     the confirmations raised for this session. The transcript and the composer render what they are
     given and know nothing about the backend. -->
<script lang="ts">
  import { onDestroy } from 'svelte';
  import { t } from '../../i18n/messages';
  import { Loader2, Sparkles } from 'lucide-svelte';
  import { aiTranscripts, dropAITranscript } from '../../stores/aiChatState';
  import { pendingAIConfirms } from '../../stores/aiConfirmState';
  import { emptyAIChatState, type AIHistoryMessage } from './chatState';
  import { answerAIConfirm, cancelAIChat, loadAIChatHistory, sendAIChat } from '../../actions/aiActions';
  import ChatTranscript from './ChatTranscript.svelte';
  import ChatComposer from './ChatComposer.svelte';
  import AIConfirmPrompt from './AIConfirmPrompt.svelte';

  export let sessionId = '';
  /** The directory the local file pane stands on; empty when the pane is closed. */
  export let localRoot = '';

  // One chat id per panel mount. The backend keys its transcripts, its cancel slots and its event
  // stream by it, so a remounted panel (a dragged tab, a collapse) starts a conversation the events
  // of the old one cannot reach - and every step naming a different id belongs to another window.
  const chatId = `ai-${sessionId}-${Math.random().toString(36).slice(2, 8)}`;

  $: chat = $aiTranscripts[chatId] ?? emptyAIChatState();
  // Only this session's questions belong in this window: the backend accepts an answer from the
  // window the ask was raised in, so a foreign one here could only ever be refused.
  $: questions = $pendingAIConfirms.filter((q) => q.sessionId === sessionId);

  let composerError = '';
  // True from the click until the send returns. The backend's own `start` event is what usually
  // opens the turn, but it arrives after the call is already running, and in that gap a second
  // click would only be refused by the chat being busy.
  let sending = false;
  let history: AIHistoryMessage[] = [];

  async function onSend(event: CustomEvent<string>) {
    if (sending) return;
    sending = true;
    composerError = await sendAIChat(chatId, event.detail, localRoot);
    sending = false;
  }

  function onStop() {
    void cancelAIChat(chatId);
  }

  async function onAnswer(event: CustomEvent<{ requestId: string; allow: boolean }>) {
    await answerAIConfirm(sessionId, event.detail.requestId, event.detail.allow);
  }

  // One bounded read per expansion. The history only grows, so a transcript read for an earlier
  // turn is a prefix of the one that covers a later tool - and a tool row can only be opened once
  // its own entry exists, which is why the child asks again rather than trusting what is in hand.
  async function onExpand() {
    history = await loadAIChatHistory(chatId);
  }

  onDestroy(() => dropAITranscript(chatId));
</script>

<div class="ai-panel">
  <div class="ai-header">
    <Sparkles size={14} />
    <span class="title">{$t('ai.panel.title')}</span>
    {#if chat.turnRunning || sending}
      <span class="running"><Loader2 size={13} /></span>
    {/if}
  </div>

  <ChatTranscript rows={chat.rows} {history} on:expand={onExpand} />

  {#each questions as question (question.requestId)}
    <AIConfirmPrompt {question} on:answer={onAnswer} />
  {/each}

  <ChatComposer busy={chat.turnRunning || sending} error={composerError} on:send={onSend} on:stop={onStop} />
</div>

<style>
  .ai-panel {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    overflow: hidden;
  }
  .ai-header {
    display: flex;
    align-items: center;
    gap: 6px;
    flex-shrink: 0;
    padding: 6px 10px;
    background: var(--bg-tertiary);
    border-bottom: 1px solid var(--border-color);
    color: var(--text-secondary);
  }
  .title {
    flex: 1;
    font-size: 12px;
    color: var(--text-bright);
  }
  .running :global(svg) {
    animation: ai-panel-spin 1s linear infinite;
  }
  @keyframes ai-panel-spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
</style>
