<!-- The chat door for one session: it owns the chat id, the transcript slice that id selects, and
     the confirmations raised for this session. The transcript and the composer render what they are
     given and know nothing about the backend. -->
<script lang="ts">
  import { createEventDispatcher, onDestroy } from 'svelte';
  import { t } from '../../i18n/messages';
  import { FolderOpen, History, Loader2, MessageSquarePlus, Sparkles, X } from 'lucide-svelte';
  import { aiTranscripts, ensureAIChatId, endStaleAIChat, startNewAIChat } from '../../stores/aiChatState';
  import { pendingAIConfirms } from '../../stores/aiConfirmState';
  import { aiTurnPhase, emptyAIChatState, type AIHistoryMessage } from './chatState';
  import { createSendGuard } from './sendGuard';
  import {
    answerAIConfirm,
    cancelAIChat,
    listAIChats,
    loadAIChatHistory,
    restoreAIChat,
    sendAIChat,
    type AIChatSummary,
  } from '../../actions/aiActions';
  import ChatTranscript from './ChatTranscript.svelte';
  import ChatComposer from './ChatComposer.svelte';
  import ChatHistory from './ChatHistory.svelte';
  import AIConfirmPrompt from './AIConfirmPrompt.svelte';

  export let sessionId = '';
  /** The directory the local file pane stands on; empty when the pane is closed. */
  export let localRoot = '';
  // The home dock has no session header with a toggle in it: once a connection window appears the
  // top-bar button that opened the dock disappears by its own rule, so the panel has to carry its
  // own way out or the open chat could never be closed.
  export let closable = false;
  // The session panel occupies the column the file browser normally owns, so it carries the way
  // back. The home dock has no file column to return to and leaves this off.
  export let filesToggle = false;

  const dispatch = createEventDispatcher<{ close: void; files: void }>();

  // The id is per session, not per mount: the backend keys its transcript, its cancel slot and its
  // event stream by it, so collapsing the panel to use the file manager and coming back lands in
  // the same conversation instead of an empty one. "New chat" is what mints a fresh id.
  let chatId = ensureAIChatId(sessionId);

  $: chat = $aiTranscripts[chatId] ?? emptyAIChatState();
  // Only this session's questions belong in this window: the backend accepts an answer from the
  // window the ask was raised in, so a foreign one here could only ever be refused.
  $: questions = $pendingAIConfirms.filter((q) => q.sessionId === sessionId);

  let composerError = '';
  // True from the click until the backend's event stream takes the turn over - which it does at
  // the first event, a beat after the RPC starts, and a second click in that gap would otherwise
  // queue onto a chat about to be busy. It deliberately does NOT wait for the RPC to return:
  // that promise can stop resolving entirely when the Go call dies in a panic Wails swallows
  // without completing the callback, and a busy flag waiting on it would spin "thinking" over a
  // dead turn with Stop unable to clear it. The guard steps down on the first event for this
  // chat, or on timeout if the backend never speaks at all (see sendGuard.ts).
  let sending = false;
  let sendingChatId = '';
  const sendGuard = createSendGuard(() => {
    sending = false;
  });

  // From the first event onward, `chat.turnRunning` is the authoritative busy flag; the guard
  // must not stand behind it. Observing the store is how the handover is noticed.
  const stopTranscriptWatch = aiTranscripts.subscribe((all) => {
    if (sendingChatId) sendGuard.observe(all[sendingChatId]);
  });
  onDestroy(stopTranscriptWatch);

  let history: AIHistoryMessage[] = [];

  // A send whose RPC settled with the backend never speaking for it was never delivered: the
  // api layer resolves the fallback without calling anything when the bridge object is missing,
  // and a panel that only echoes the RPC's own failure would show that silence as success.
  const CHAT_NOT_DELIVERED = 'the assistant sent nothing back; the chat bridge may be down';

  async function onSend(event: CustomEvent<string>) {
    if (sending) return;
    sending = true;
    sendingChatId = chatId;
    const baseline = chat.rows.length;
    try {
      sendGuard.start(baseline);
      const failure = await sendAIChat(chatId, sessionId, event.detail, localRoot);
      // The rows check covers the one case the guard cannot see: events that arrived after
      // its timeout had already stood the panel down, late but real.
      const delivered = sendGuard.handedOff || ($aiTranscripts[chatId]?.rows.length ?? 0) > baseline;
      composerError = failure !== '' ? failure : delivered ? '' : CHAT_NOT_DELIVERED;
    } finally {
      // A throw anywhere below start() must never latch the panel busy: if the guard never
      // armed, no timeout exists to release `sending`, and Stop would have nothing to show.
      sendGuard.settle();
      sendingChatId = '';
      sending = false;
      // The watchdog: this RPC settling means the backend send is over, so a transcript still
      // reporting a running turn has missed its terminal event - and no further events will
      // arrive to close it. Without this the panel stays shut to the next message.
      if ($aiTranscripts[chatId]?.turnRunning) endStaleAIChat(chatId);
    }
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

  // New chat is disabled while a turn runs: the stop button owns that conversation until it ends,
  // and replacing the id underneath a running send would strand its events in a transcript nobody
  // renders.
  function onNewChat() {
    if (chat.turnRunning || sending) return;
    chatId = startNewAIChat(sessionId);
    history = [];
    composerError = '';
    // The header buttons stay live over the history view, so the new chat has to close it:
    // the body shows one or the other, and a fresh transcript hidden behind the list would
    // make the click look dead.
    historyOpen = false;
  }

  let historyOpen = false;
  let chats: AIChatSummary[] = [];
  let historyError = '';
  let restoring = false;

  // The History button toggles the panel body between the transcript and the saved list. The
  // list is read on each open, not kept: it changes with every finished send and with prune, and
  // a stale view offering a conversation prune already deleted would be the worse failure.
  async function toggleHistory() {
    if (historyOpen) {
      historyOpen = false;
      return;
    }
    historyOpen = true;
    historyError = '';
    try {
      chats = await listAIChats();
    } catch (e) {
      chats = [];
      historyError = e instanceof Error ? e.message : String(e);
    }
  }

  async function onRestore(event: CustomEvent<string>) {
    if (restoring) return;
    restoring = true;
    historyError = await restoreAIChat(chatId, event.detail);
    restoring = false;
    if (!historyError) historyOpen = false;
  }
</script>

<div class="ai-panel">
  <div class="ai-header">
    <Sparkles size={14} />
    <span class="title">{$t('ai.panel.title')}</span>
    {#if chat.turnRunning || sending}
      <span class="running"><Loader2 size={13} /></span>
    {/if}
    <button
      class="icon-btn"
      type="button"
      title={$t('ai.panel.newChat')}
      aria-label={$t('ai.panel.newChat')}
      disabled={chat.turnRunning || sending}
      on:click={onNewChat}
    >
      <MessageSquarePlus size={14} />
    </button>
    <button
      class="icon-btn"
      type="button"
      class:active={historyOpen}
      title={$t('ai.panel.history')}
      aria-label={$t('ai.panel.history')}
      aria-pressed={historyOpen}
      on:click={() => void toggleHistory()}
    >
      <History size={14} />
    </button>
    {#if filesToggle}
      <button
        class="icon-btn"
        type="button"
        title={$t('tiles.showFiles')}
        aria-label={$t('tiles.showFiles')}
        on:click={() => dispatch('files')}
      >
        <!-- FolderOpen, not a panel glyph: the panel-hide icons already mean "hide the right
             column" in the tile header, and reusing one here read as "hide the AI panel too".
             This icon is the file browser's own, in every tree row of the app. -->
        <FolderOpen size={14} />
      </button>
    {/if}
    {#if closable}
      <button
        class="icon-btn"
        type="button"
        title={$t('ai.panel.close')}
        aria-label={$t('ai.panel.close')}
        on:click={() => dispatch('close')}
      >
        <X size={14} />
      </button>
    {/if}
  </div>

  {#if historyOpen}
    <ChatHistory {chats} error={historyError} busy={restoring} on:restore={onRestore} />
  {:else}
    <ChatTranscript rows={chat.rows} {history} phase={aiTurnPhase(chat, chat.turnRunning || sending)} on:expand={onExpand} />

    {#each questions as question (question.requestId)}
      <AIConfirmPrompt {question} on:answer={onAnswer} />
    {/each}

    <ChatComposer busy={chat.turnRunning || sending} error={composerError} on:send={onSend} on:stop={onStop} />
  {/if}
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
  .icon-btn {
    display: inline-flex;
    padding: 3px;
    border: none;
    border-radius: 4px;
    background: none;
    color: var(--text-secondary);
    cursor: pointer;
  }
  .icon-btn:hover:not(:disabled) {
    color: var(--accent);
    background: var(--bg-input);
  }
  /* The History button is a toggle: the pressed state has to be visible, or the second press
     that returns to the transcript looks like a dead button. */
  .icon-btn.active {
    color: var(--accent);
    background: var(--bg-input);
  }
  .icon-btn:disabled {
    opacity: 0.5;
    cursor: default;
  }
  @keyframes ai-panel-spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
</style>
