<!-- One tool call as the reader sees it: a human sentence with its state icon, and the request and
     output kept behind the chevron until asked for. The row carries no knowledge of the stream -
     chatState.ts decided the status, and the parent holds the open/closed state. -->
<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import { t } from '../../i18n/messages';
  import { prettyToolName, toolLabelKey, type AIRow } from './chatState';
  import { Check, ChevronRight, Loader2, X } from 'lucide-svelte';

  export let row: AIRow;
  export let open = false;
  /** The complete output for an open row; empty while collapsed or before the history read lands. */
  export let full = '';

  const dispatch = createEventDispatcher<{ toggle: void }>();

  // The progressive phrase is deliberate: "Looking for saved connections…" reads the way the
  // wait feels while the spinner runs, and a check mark turns the same words into a done report.
  function label(): string {
    const key = toolLabelKey(row.tool);
    return key ? $t(key) : prettyToolName(row.tool);
  }

  function stateLabel(): string {
    if (row.status === 'declined') return $t('ai.panel.declined');
    if (row.status === 'failed') return $t('ai.panel.failed');
    return '';
  }
</script>

<div class="tool">
  <button
    class="head"
    type="button"
    aria-expanded={open}
    disabled={row.status === 'running'}
    title={$t('ai.panel.output')}
    on:click={() => dispatch('toggle')}
  >
    <span class="state" aria-hidden="true">
      {#if row.status === 'running'}
        <span class="spin"><Loader2 size={13} /></span>
      {:else if row.status === 'declined' || row.status === 'failed'}
        <X size={13} />
      {:else}
        <Check size={13} />
      {/if}
    </span>
    <span class="label">{label()}</span>
    {#if stateLabel()}
      <span class="status">{stateLabel()}</span>
    {/if}
    {#if row.status !== 'running'}
      <span class="caret" class:open aria-hidden="true"><ChevronRight size={13} /></span>
    {/if}
  </button>
  {#if row.status === 'running'}
    <!-- While it runs there is no result, but the arguments are worth showing: an exec row that
         only says "Running a command…" hides the command being run. -->
    <pre class="detail">{row.detail}</pre>
  {:else if open}
    <pre class="detail">{row.detail}</pre>
    {#if full}
      <pre class="detail full">{full}</pre>
    {/if}
  {/if}
</div>

<style>
  .tool {
    display: flex;
    flex-direction: column;
    gap: 3px;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 5px;
    padding: 2px 4px;
    margin-left: -4px;
    border: none;
    border-radius: 4px;
    background: none;
    color: var(--text-secondary);
    font-size: 12px;
    cursor: pointer;
    text-align: left;
  }
  .head:hover:not(:disabled) {
    color: var(--accent);
    background: var(--bg-input);
  }
  .head:disabled {
    cursor: default;
  }
  .state {
    display: inline-flex;
    color: var(--text-bright);
  }
  .spin :global(svg) {
    animation: ai-tool-spin 1s linear infinite;
  }
  @keyframes ai-tool-spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }
  .label {
    color: var(--text-bright);
  }
  .status {
    color: var(--danger);
  }
  .caret {
    display: inline-flex;
    transition: transform 0.1s;
  }
  .caret.open {
    transform: rotate(90deg);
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
  @media (prefers-reduced-motion: reduce) {
    .caret {
      transition: none;
    }
    .spin :global(svg) {
      animation: none;
    }
  }
</style>
