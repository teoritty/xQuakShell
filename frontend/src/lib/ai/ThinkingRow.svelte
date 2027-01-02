<!-- One model call's reasoning summary as the reader sees it. While live it streams expanded, and
     only the one-line cue is the status region: role="status" re-announces its whole text on every
     change, and the streaming body changes every couple hundred milliseconds, so a status region
     around it would be an announcement storm for a screen reader. The body is aria-hidden while it
     streams and readable on demand once the row finalizes. Once finalized it collapses behind a
     header, because a summary of someone else's deliberation is not worth its vertical height on
     every turn - but it stays one click away, the way finished tool rows are. The row carries no
     knowledge of the stream: chatState.ts decided the status, and the parent holds the open/closed
     state. -->
<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import { t } from '../../i18n/messages';
  import { Brain, ChevronRight } from 'lucide-svelte';
  import type { AIRow } from './chatState';
  import Markdown from './Markdown.svelte';

  export let row: AIRow;
  export let open = false;

  const dispatch = createEventDispatcher<{ toggle: void }>();
</script>

<div class="thought">
  {#if row.status === 'running'}
    <div class="live">
      <span class="head">
        <span class="state" aria-hidden="true"><Brain size={12} /></span>
        <span class="label cue" role="status">{$t('ai.panel.thinking')}</span>
      </span>
      <div class="body" aria-hidden="true">
        <Markdown text={row.detail} />
      </div>
    </div>
  {:else}
    <button
      class="head"
      type="button"
      aria-expanded={open}
      aria-label={$t('ai.panel.thoughtTitle')}
      on:click={() => dispatch('toggle')}
    >
      <span class="state" aria-hidden="true"><Brain size={12} /></span>
      <span class="label">{$t('ai.panel.thoughtTitle')}</span>
      <span class="caret" class:open aria-hidden="true"><ChevronRight size={12} /></span>
    </button>
    {#if open}
      <div class="body">
        <Markdown text={row.detail} />
      </div>
    {/if}
  {/if}
</div>

<style>
  .thought {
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
  button.head:hover {
    color: var(--accent);
    background: var(--bg-input);
  }
  .state {
    display: inline-flex;
    color: var(--text-secondary);
  }
  .label {
    color: var(--text-secondary);
  }
  .label.cue {
    font-style: italic;
  }
  .caret {
    display: inline-flex;
    transition: transform 0.1s;
  }
  .caret.open {
    transform: rotate(90deg);
  }
  /* Muted and smaller than the answer it belongs to: this is the deliberation behind the prose,
     and while it streams it must never outshine the answer row the call will produce. */
  .body {
    font-size: 12px;
    color: var(--text-secondary);
    border-left: 2px solid var(--border-color);
    padding-left: 8px;
    margin-left: 2px;
  }
  @media (prefers-reduced-motion: reduce) {
    .caret {
      transition: none;
    }
  }
</style>
