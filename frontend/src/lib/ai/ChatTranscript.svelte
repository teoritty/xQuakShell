<!-- The conversation as the event stream describes it. Presentational: the rows are already
     ordered and labelled by chatState.ts, and this component only decides how each one looks. -->
<script lang="ts">
  import { afterUpdate, createEventDispatcher } from 'svelte';
  import { Sparkles } from 'lucide-svelte';
  import { t } from '../../i18n/messages';
  import { fullToolOutput, hasFullToolOutput, type AIRow, type AIHistoryMessage } from './chatState';
  import Markdown from './Markdown.svelte';
  import AIToolRow from './AIToolRow.svelte';
  import ThinkingRow from './ThinkingRow.svelte';

  export let rows: AIRow[] = [];
  /** Loaded on the first expand: an event detail is capped, so the full text is a separate read. */
  export let history: AIHistoryMessage[] = [];
  /** The turn's current phase as AIPanel derives it from the chat state (aiTurnPhase): null when
      the rows already show the work, otherwise an i18n key naming what the turn waits on. Derived
      in one place so the spinner and the transcript can never tell different stories - the old
      local guess here is what let "agent thinking" outlive the turn. */
  export let phase: { key: string } | null = null;

  const dispatch = createEventDispatcher<{ expand: void }>();

  let scroller: HTMLElement;
  let openSeq: number | null = null;
  let follow = true;
  let renderedCount = 0;
  let lastUserSeq = 0;

  // The panel follows the conversation while the reader is at the bottom, and stops the moment they
  // scroll up - a running tool must not yank an answer they are re-reading out of view.
  function onScroll() {
    if (!scroller) return;
    follow = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 24;
  }

  afterUpdate(() => {
    if (!scroller || rows.length === renderedCount) return;
    renderedCount = rows.length;
    const last = rows[rows.length - 1];
    // Their own send always scrolls to the bottom, even when they had scrolled up to re-read an
    // old answer: looking at a past message is a choice, but sending a question means wanting to
    // watch what happens next. Streaming still never yanks - only user rows re-pin.
    if (last && last.kind === 'user' && last.seq !== lastUserSeq) {
      lastUserSeq = last.seq;
      follow = true;
    }
    if (follow) scroller.scrollTop = scroller.scrollHeight;
  });

  // A finished tool or thinking row is the one worth opening: while they run there is nothing
  // behind the chevron that the row itself does not already show.
  function toggle(row: AIRow) {
    if (row.status === 'running') return;
    if (row.kind !== 'tool' && row.kind !== 'thinking') return;
    if (openSeq === row.seq) {
      openSeq = null;
      return;
    }
    openSeq = row.seq;
    // Ask for a fresh read whenever the history we hold cannot answer for THIS tool row. A chat's
    // history grows between turns, so a transcript loaded for an earlier tool is a prefix of the
    // one that covers a later one - and a prefix that already has the entry is never wrong, only a
    // prefix that lacks it. Thinking rows carry their whole text in the event; no read to make.
    if (row.kind === 'tool' && !hasFullToolOutput(history, rows, row.seq)) dispatch('expand');
  }
</script>

<div class="transcript" bind:this={scroller} on:scroll={onScroll} role="log" aria-live="polite">
  {#if rows.length === 0}
    <div class="empty-state">
      <span class="empty-mark" aria-hidden="true"><Sparkles size={18} /></span>
      <span class="empty-title">{$t('ai.panel.empty.title')}</span>
      <span class="empty-hint">{$t('ai.panel.empty.hint')}</span>
    </div>
  {/if}
  {#each rows as row (row.seq)}
    <div class="row {row.kind}" class:declined={row.status === 'declined'} class:failed={row.status === 'failed'}>
      {#if row.kind === 'tool'}
        <AIToolRow
          {row}
          open={openSeq === row.seq}
          full={openSeq === row.seq ? fullToolOutput(history, rows, row.seq) || row.detail : ''}
          on:toggle={() => toggle(row)}
        />
      {:else if row.kind === 'user'}
        <div class="bubble me">
          <span class="who">{$t('ai.panel.you')}</span>
          <span class="me-text">{row.detail}</span>
        </div>
      {:else if row.kind === 'answer'}
        <div class="bubble assistant">
          <span class="who">{$t('ai.panel.assistant')}</span>
          <Markdown text={row.detail} />
        </div>
      {:else if row.kind === 'thinking'}
        <ThinkingRow {row} open={openSeq === row.seq} on:toggle={() => toggle(row)} />
      {:else if row.kind === 'truncated'}
        <div class="truncated-note" role="note">
          <span class="cue">{$t('ai.panel.truncated')}</span>
        </div>
      {:else}
        <pre class="detail">{row.detail}</pre>
      {/if}
    </div>
  {/each}
  {#if phase}
    <div class="phase" role="status">
      <span class="dots" aria-hidden="true"><i></i><i></i><i></i></span>
      <span class="cue">{$t(phase.key)}</span>
    </div>
  {/if}
</div>

<style>
  .transcript {
    display: flex;
    flex-direction: column;
    gap: 8px;
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 8px 10px;
  }
  /* An empty panel is a room, not a form: the greeting floats in the middle of the
     space the conversation will grow into. A paragraph pinned to the top left a tall
     empty chat looking broken - text at the ceiling, blank below it. The mark stays
     quiet on purpose; this is a welcome, not an advertisement. */
  .empty-state {
    flex: 1;
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 6px;
    padding: 16px;
    text-align: center;
  }
  .empty-mark {
    display: inline-flex;
    color: var(--accent);
    opacity: 0.45;
  }
  .empty-title {
    font-size: 14px;
    color: var(--text-bright);
  }
  .empty-hint {
    font-size: 12px;
    line-height: 1.5;
    max-width: 30ch;
    color: var(--text-secondary);
  }
  .row {
    display: flex;
    flex-direction: column;
    gap: 3px;
    font-size: 12px;
  }
  /* The dialogue half of the transcript reads as a chat: the user's line hugs the right edge and
     the assistant's answer the left, each in its own bubble, so a glance tells who said what even
     mid-scroll. Tool and error rows stay flat by design - they are system events, not speakers. */
  .row.user {
    align-items: flex-end;
  }
  .bubble {
    max-width: 88%;
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 6px 9px;
    border: 1px solid var(--border-color);
    border-radius: 8px;
    font-size: 12px;
  }
  .bubble.me {
    background: var(--bg-input);
  }
  .bubble.assistant {
    background: var(--bg-secondary);
  }
  .who {
    font-size: 10px;
    letter-spacing: 0.04em;
    text-transform: uppercase;
    color: var(--text-secondary);
  }
  .me-text {
    white-space: pre-wrap;
    word-break: break-word;
    color: var(--text-bright);
  }
  .row.tool,
  .row.error {
    border-left: 2px solid var(--border-color);
    padding-left: 8px;
  }
  .row.error,
  .row.declined,
  .row.failed {
    border-left-color: var(--danger);
  }
  /* Error and unrecognised rows still use this; the tool row carries its own copy inside
     AIToolRow.svelte, where the collapsed/expanded logic lives. */
  .detail {
    margin: 0;
    font-family: var(--font-mono, monospace);
    font-size: 12px;
    white-space: pre-wrap;
    word-break: break-word;
    color: var(--text-secondary);
  }
  .phase {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 2px 4px;
    font-size: 12px;
    color: var(--text-secondary);
  }
  /* The cut-off note sits where the answer stopped: muted text, not an error row - the turn
     finished as far as the provider allowed, and the sentence says how to get the rest. */
  .truncated-note {
    padding: 2px 4px;
    font-size: 12px;
    color: var(--text-secondary);
    border-left: 2px solid var(--warning, var(--border-color));
    padding-left: 8px;
  }
  .cue {
    font-style: italic;
  }
  .dots {
    display: inline-flex;
    gap: 3px;
  }
  .dots i {
    width: 4px;
    height: 4px;
    border-radius: 50%;
    background: var(--text-secondary);
    animation: ai-dot 1.2s ease-in-out infinite;
  }
  .dots i:nth-child(2) {
    animation-delay: 0.15s;
  }
  .dots i:nth-child(3) {
    animation-delay: 0.3s;
  }
  @keyframes ai-dot {
    0%, 60%, 100% { transform: translateY(0); opacity: 0.45; }
    30% { transform: translateY(-3px); opacity: 1; }
  }
  @media (prefers-reduced-motion: reduce) {
    .dots i {
      animation: none;
      opacity: 0.7;
    }
  }
</style>
