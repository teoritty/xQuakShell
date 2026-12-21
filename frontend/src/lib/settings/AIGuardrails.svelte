<script lang="ts">
  // The two free-form guardrails of the AI tab. Presentational: edits mutate the shared draft and
  // hand the save back to the section, which owns the re-auth shape - a guardrail edit costs the
  // master password, and the section is the one that knows whether the password was asked for.
  import { t } from '../../i18n/messages';
  import type { SettingsDraft } from './settingsDraft';
  import {
    DEFAULT_ALWAYS_CONFIRM_COMMANDS,
    STOP_LIST_MAX_PATTERNS,
    STOP_PATTERN_MAX_CHARS,
    SYSTEM_PROMPT_MAX_CHARS,
    stoplistMatch,
  } from '../ai/stoplist';

  export let draft: SettingsDraft;
  export let busy = false;
  export let apply: () => void;

  let newPattern = '';
  let testCommand = '';

  $: testHit = testCommand.trim() ? stoplistMatch(draft.aiAlwaysConfirmCommands, testCommand) : null;

  function addPattern() {
    const p = newPattern.trim();
    if (!p) return;
    if (draft.aiAlwaysConfirmCommands.includes(p)) return;
    if (draft.aiAlwaysConfirmCommands.length >= STOP_LIST_MAX_PATTERNS) return;
    draft.aiAlwaysConfirmCommands = [...draft.aiAlwaysConfirmCommands, p];
    newPattern = '';
    apply();
  }

  function removePattern(index: number) {
    draft.aiAlwaysConfirmCommands = draft.aiAlwaysConfirmCommands.filter((_, i) => i !== index);
    apply();
  }

  function editPattern(index: number, event: Event) {
    const value = (event.currentTarget as HTMLInputElement).value;
    draft.aiAlwaysConfirmCommands = draft.aiAlwaysConfirmCommands.map((p, i) => (i === index ? value : p));
    apply();
  }

  function restoreDefaults() {
    draft.aiAlwaysConfirmCommands = [...DEFAULT_ALWAYS_CONFIRM_COMMANDS];
    apply();
  }
</script>

<div class="guard-block">
  <span class="guard-label">{$t('settings.ai.prompt')}</span>
  <p class="setting-hint">{$t('settings.ai.prompt.hint')}</p>
  <textarea
    class="prompt-box"
    rows="3"
    maxlength={SYSTEM_PROMPT_MAX_CHARS}
    bind:value={draft.aiSystemPrompt}
    disabled={busy}
    aria-label={$t('settings.ai.prompt')}
    on:blur={() => apply()}
  ></textarea>
  <div class="guard-foot">
    <span class="guard-count">{$t('settings.ai.prompt.count', { current: draft.aiSystemPrompt.length, max: SYSTEM_PROMPT_MAX_CHARS })}</span>
    {#if draft.aiSystemPrompt}
      <button type="button" class="btn-secondary" disabled={busy} on:click={() => { draft.aiSystemPrompt = ''; apply(); }}>
        {$t('settings.ai.prompt.clear')}
      </button>
    {/if}
  </div>
</div>

<div class="guard-block">
  <span class="guard-label">{$t('settings.ai.stoplist')}</span>
  <p class="setting-hint">{$t('settings.ai.stoplist.hint')}</p>

  {#each draft.aiAlwaysConfirmCommands as pattern, i (i)}
    <div class="stop-row">
      <input
        class="key-input mono"
        type="text"
        value={pattern}
        maxlength={STOP_PATTERN_MAX_CHARS}
        disabled={busy}
        aria-label={$t('settings.ai.stoplist.pattern')}
        on:change={(e) => editPattern(i, e)}
      />
      <button type="button" class="btn-secondary" disabled={busy} aria-label={$t('settings.ai.stoplist.remove')} on:click={() => removePattern(i)}>
        ×
      </button>
    </div>
  {/each}

  <div class="stop-row">
    <input
      class="key-input mono"
      type="text"
      bind:value={newPattern}
      maxlength={STOP_PATTERN_MAX_CHARS}
      placeholder={$t('settings.ai.stoplist.add.placeholder')}
      aria-label={$t('settings.ai.stoplist.add.placeholder')}
      disabled={busy || draft.aiAlwaysConfirmCommands.length >= STOP_LIST_MAX_PATTERNS}
      on:keydown={(e) => e.key === 'Enter' && addPattern()}
    />
    <button type="button" class="btn-secondary" disabled={busy || !newPattern.trim()} on:click={addPattern}>
      {$t('settings.ai.stoplist.add')}
    </button>
    <button type="button" class="btn-secondary" disabled={busy} on:click={restoreDefaults}>
      {$t('settings.ai.stoplist.restore')}
    </button>
  </div>
  {#if draft.aiAlwaysConfirmCommands.length >= STOP_LIST_MAX_PATTERNS}
    <p class="setting-hint">{$t('settings.ai.stoplist.limit', { max: STOP_LIST_MAX_PATTERNS })}</p>
  {/if}

  <div class="stop-row stop-test">
    <input
      class="key-input"
      type="text"
      bind:value={testCommand}
      placeholder={$t('settings.ai.stoplist.test.placeholder')}
      aria-label={$t('settings.ai.stoplist.test.placeholder')}
    />
    {#if testCommand.trim()}
      <span class="test-result" class:hit={testHit !== null} class:miss={testHit === null}>
        {testHit === null ? $t('settings.ai.stoplist.test.miss') : $t('settings.ai.stoplist.test.hit', { pattern: testHit })}
      </span>
    {/if}
  </div>
</div>

<style>
  .guard-block { display: flex; flex-direction: column; gap: 6px; }
  .guard-label { font-size: 12px; color: var(--text-secondary); }
  .guard-foot { display: flex; align-items: center; gap: 8px; justify-content: space-between; }
  .guard-count { font-size: 11px; color: var(--text-secondary); }
  .prompt-box {
    padding: 6px 8px;
    border-radius: 6px;
    border: 1px solid var(--border-color);
    background: transparent;
    color: inherit;
    font: inherit;
    font-size: 12px;
    resize: vertical;
  }
  .stop-row { display: flex; gap: 8px; align-items: center; }
  .key-input { flex: 1; min-width: 0; padding: 6px 8px; border-radius: 6px; border: 1px solid var(--border-color); background: transparent; color: inherit; }
  .mono { font-family: monospace; font-size: 11px; }
  .btn-secondary { padding: 6px 10px; border-radius: 6px; border: 1px solid var(--border-color); background: transparent; color: inherit; cursor: pointer; font-size: 12px; }
  .btn-secondary:disabled { opacity: 0.5; cursor: default; }
  .stop-test { margin-top: 2px; }
  .test-result { font-size: 11px; white-space: nowrap; }
  .test-result.hit { color: var(--accent); }
  .test-result.miss { color: var(--text-secondary); }
</style>
