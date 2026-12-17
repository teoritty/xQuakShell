<!-- The conversation as the event stream describes it. Presentational: the rows are already
     ordered and labelled by chatState.ts, and this component only decides how each one looks. -->
<script lang="ts">
  import { afterUpdate, createEventDispatcher } from 'svelte';
  import { t } from '../../i18n/messages';
  import { fullToolOutput, hasFullToolOutput, type AIRow, type AIHistoryMessage, type AIToolStatus } from './chatState';
  import Markdown from './Markdown.svelte';
  import { ChevronRight, Loader2 } from 'lucide-svelte';

  export let rows: AIRow[] = [];
  /** Loaded on the first expand: an event detail is capped, so the full text is a separate read. */
  export let history: AIHistoryMessage[] = [];

  const dispatch = createEventDispatcher<{ expand: void }>();

  let scroller: HTMLElement;
  let openSeq: number | null = null;
  let follow = true;
  let renderedCount = 0;

  // The panel follows the conversation while the reader is at the bottom, and stops the moment they
  // scroll up - a running tool must not yank an answer they are re-reading out of view.
  function onScroll() {
    if (!scroller) return;
    follow = scroller.scrollHeight - scroller.scrollTop - scroller.clientHeight < 24;
  }

  afterUpdate(() => {
    if (!scroller || rows.length === renderedCount) return;
    renderedCount = rows.length;
    if (follow) scroller.scrollTop = scroller.scrollHeight;
  });

  // A finished tool row is the only one worth opening: while it runs there is no result to show,
  // and the user line and the answer already carry their whole text.
  function toggle(row: AIRow) {
    if (row.kind !== 'tool' || row.status === 'running') return;
    if (openSeq === row.seq) {
      openSeq = null;
      return;
    }
    openSeq = row.seq;
    // Ask for a fresh read whenever the history we hold cannot answer for THIS row. A chat's
    // history grows between turns, so a transcript loaded for an earlier tool is a prefix of the
    // one that covers a later one - and a prefix that already has the entry is never wrong, only a
    // prefix that lacks it.
    if (!hasFullToolOutput(history, rows, row.seq)) dispatch('expand');
  }

  function statusLabel(status: AIToolStatus | ''): string {
    switch (status) {
      case 'running':
        return $t('ai.panel.running');
      case 'declined':
        return $t('ai.panel.declined');
      case 'failed':
        return $t('ai.panel.failed');
      default:
        return '';
    }
  }
</script>

<div class="transcript" bind:this={scroller} on:scroll={onScroll} role="log" aria-live="polite">
  {#if rows.length === 0}
    <p class="empty">{$t('ai.panel.empty')}</p>
  {/if}
  {#each rows as row (row.seq)}
    <div class="row {row.kind}" class:declined={row.status === 'declined'} class:failed={row.status === 'failed'}>
      {#if row.kind === 'tool'}
        <button
          class="tool-head"
          type="button"
          aria-expanded={openSeq === row.seq}
          title={$t('ai.panel.output')}
          on:click={() => toggle(row)}
        >
          {#if row.status === 'running'}
            <span class="spin" aria-hidden="true"><Loader2 size={13} /></span>
          {:else}
            <span class="caret" class:open={openSeq === row.seq} aria-hidden="true"><ChevronRight size={13} /></span>
          {/if}
          <span class="tool-name">{row.tool}</span>
          <span class="tool-status">{statusLabel(row.status)}</span>
        </button>
        <pre class="detail">{row.detail}</pre>
        {#if openSeq === row.seq}
          <pre class="detail full">{fullToolOutput(history, rows, row.seq) || row.detail}</pre>
        {/if}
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
      {:else}
        <pre class="detail">{row.detail}</pre>
      {/if}
    </div>
  {/each}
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
  .empty {
    margin: 0;
    font-size: 12px;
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
  .tool-head {
    display: flex;
    align-items: center;
    gap: 5px;
    padding: 0;
    border: none;
    background: none;
    color: var(--text-secondary);
    font-size: 12px;
    cursor: pointer;
  }
  .tool-head:hover {
    color: var(--accent);
  }
  .caret,
  .spin {
    display: inline-flex;
  }
  .caret {
    transition: transform 0.1s;
  }
  .caret.open {
    transform: rotate(90deg);
  }
  .spin :global(svg) {
    animation: ai-spin 1s linear infinite;
  }
  @keyframes ai-spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
  .tool-name {
    color: var(--text-bright);
  }
  .tool-status {
    color: var(--text-secondary);
  }
  .declined .tool-status,
  .failed .tool-status {
    color: var(--danger);
  }
  .detail {
    margin: 0;
    font-family: var(--font-mono, monospace);
    font-size: 12px;
    white-space: pre-wrap;
    word-break: break-word;
    color: var(--text-secondary);
  }
  .full {
    color: var(--text-bright);
    border-top: 1px solid var(--border-color);
    padding-top: 4px;
  }
</style>
