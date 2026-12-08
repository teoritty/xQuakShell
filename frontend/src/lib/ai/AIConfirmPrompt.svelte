<!-- One broker call put in front of the user. The arguments are shown in full: a summarised
     question is a question that cannot be checked, and the point of the strict policy is that the
     person at the keyboard decides. -->
<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import { t } from '../../i18n/messages';
  import type { AIConfirmQuestion } from '../../stores/aiConfirmState';

  export let question: AIConfirmQuestion;

  const dispatch = createEventDispatcher<{ answer: { requestId: string; allow: boolean } }>();

  function answer(allow: boolean) {
    dispatch('answer', { requestId: question.requestId, allow });
  }
</script>

<div class="prompt" role="alertdialog" aria-labelledby="ai-prompt-{question.requestId}">
  <p class="question" id="ai-prompt-{question.requestId}">
    {$t('ai.panel.confirm.question', { tool: question.tool })}
  </p>
  {#if question.targetLabel}
    <p class="target">{$t('ai.panel.confirm.target', { label: question.targetLabel })}</p>
  {/if}
  <pre class="args">{question.argsText}</pre>
  <div class="actions">
    <button class="secondary deny" type="button" on:click={() => answer(false)}>
      {$t('ai.panel.confirm.deny')}
    </button>
    <button class="primary allow" type="button" on:click={() => answer(true)}>
      {$t('ai.panel.confirm.allow')}
    </button>
  </div>
</div>

<style>
  .prompt {
    display: flex;
    flex-direction: column;
    gap: 6px;
    margin: 0 10px;
    padding: 8px 10px;
    border: 1px solid var(--accent);
    background: var(--bg-tertiary);
  }
  .question {
    margin: 0;
    font-size: 12px;
    color: var(--text-bright);
  }
  .target {
    margin: 0;
    font-size: 12px;
    color: var(--text-secondary);
  }
  .args {
    margin: 0;
    padding: 4px 6px;
    max-height: 12em;
    overflow-y: auto;
    background: var(--bg-primary);
    border: 1px solid var(--border-color);
    font-family: var(--font-mono, monospace);
    font-size: 12px;
    white-space: pre-wrap;
    word-break: break-word;
  }
  .actions {
    display: flex;
    justify-content: flex-end;
    gap: 8px;
  }
</style>
