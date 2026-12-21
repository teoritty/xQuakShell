<script lang="ts">
  // The one confirmation screen for every install, whatever the origin.
  //
  // The Install button stays disabled until every raised consent is ticked. That is a courtesy,
  // not the enforcement: the backend re-checks each grant in enforceInstallConsents and refuses an
  // install whose grants do not cover its warnings, so a caller that skipped this dialog entirely
  // still cannot install without consent.
  import { createEventDispatcher } from 'svelte';
  import { AlertTriangle, ShieldAlert } from 'lucide-svelte';
  import Modal from '../Modal.svelte';
  import BusySpinner from '../BusySpinner.svelte';
  import { t } from '../../i18n/messages';
  import {
    allConsentsGiven,
    NO_CONSENTS,
    type ConsentAnswers,
    type ConsentItem,
    type TrustWarning,
  } from './installConsent';

  export let show = false;
  export let title = '';
  /** Lines describing what is being installed: name, version, release tag. */
  export let summary: string[] = [];
  export let consents: ConsentItem[] = [];
  export let warnings: TrustWarning[] = [];
  /** Shown above everything when the install bypasses source checks. */
  export let originWarning = '';
  export let busy = false;
  /** Blocks the install outright, with a reason, when the preview says it cannot succeed. */
  export let blockedReason = '';

  const dispatch = createEventDispatcher();

  let answers: ConsentAnswers = { ...NO_CONSENTS };

  // Cleared on close, so the next open starts blank. Carrying a previous plugin's ticks forward
  // would pre-grant permissions the user answered for something else - and the two dialogs look
  // alike enough that nobody would notice.
  $: if (!show) answers = { ...NO_CONSENTS };

  $: ready = allConsentsGiven(consents, answers) && !blockedReason;

  function toggle(key: ConsentItem['key'], value: boolean) {
    answers = { ...answers, [key]: value };
  }

  // Escape and the close button are ignored while the install runs. Cancelling here only resets
  // the dialog - the backend install keeps going - so honouring it would hide a still-running
  // install and then surprise the user with a plugin they believe they abandoned.
  function requestClose() {
    if (!busy) dispatch('cancel');
  }
</script>

<Modal title={title || $t('plugins.install.title')} {show} on:close={requestClose}>
  <div class="consent-body">
    {#if originWarning}
      <div class="banner caution">
        <ShieldAlert size={14} />
        <span>{originWarning}</span>
      </div>
    {/if}

    {#if summary.length}
      <div class="summary">
        {#each summary as line}<div class="summary-line">{line}</div>{/each}
      </div>
    {/if}

    {#each warnings as warning}
      <div class="banner" class:critical={warning.severity === 'critical'} class:caution={warning.severity === 'caution'}>
        <AlertTriangle size={14} />
        <span>{warning.textKey ? $t(warning.textKey, warning.vars) : warning.text}</span>
      </div>
    {/each}

    {#if consents.length}
      <div class="consent-list">
        <div class="consent-title">{$t('security.plugin.consent.title')}</div>
        {#each consents as item (item.key)}
          <label class="consent-row">
            <input
              type="checkbox"
              checked={answers[item.key]}
              disabled={busy}
              on:change={(e) => toggle(item.key, e.currentTarget.checked)}
            />
            <span class="consent-text">
              <span class="consent-label">{$t(item.labelKey)}</span>
              <span class="consent-detail">{$t(item.detailKey)}</span>
            </span>
          </label>
        {/each}
      </div>
    {/if}

    {#if blockedReason}
      <div class="banner critical">
        <AlertTriangle size={14} />
        <span>{blockedReason}</span>
      </div>
    {/if}

    <!-- The download and signature check take seconds on a slow link. A relabelled button alone
         read as a frozen dialog, so the work gets its own line and a moving bar. -->
    {#if busy}
      <div class="progress" role="status" aria-live="polite">
        <div class="progress-line">
          <BusySpinner size={13} />
          <span>{$t('plugins.install.progress')}</span>
        </div>
        <div class="progress-track"><div class="progress-bar"></div></div>
      </div>
    {/if}
  </div>

  <div class="dialog-actions">
    <button class="secondary" disabled={busy} on:click={() => dispatch('cancel')}>
      {$t('common.cancel')}
    </button>
    <button class="primary with-icon" disabled={!ready || busy} on:click={() => dispatch('confirm', { answers })}>
      {#if busy}<BusySpinner />{$t('plugins.install.busy')}{:else}{$t('plugins.install.confirm')}{/if}
    </button>
  </div>
</Modal>

<style>
  .consent-body {
    display: flex;
    flex-direction: column;
    gap: 10px;
    max-width: 60ch;
  }

  .summary {
    display: flex;
    flex-direction: column;
    gap: 2px;
    font-size: 12px;
  }

  .summary-line {
    overflow-wrap: anywhere;
  }

  .banner {
    display: flex;
    align-items: flex-start;
    gap: 7px;
    padding: 8px 10px;
    border-radius: 5px;
    font-size: 11.5px;
    line-height: 1.45;
  }

  .banner.caution {
    background: rgba(196, 144, 64, 0.14);
    color: var(--warning);
  }

  .banner.critical {
    background: rgba(197, 80, 80, 0.14);
    color: var(--danger);
  }

  .consent-list {
    display: flex;
    flex-direction: column;
    gap: 8px;
  }

  .consent-title {
    font-size: 12px;
    font-weight: 600;
  }

  .consent-row {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    cursor: pointer;
  }

  .consent-text {
    display: flex;
    flex-direction: column;
    gap: 1px;
  }

  .consent-label {
    font-size: 12px;
  }

  .consent-detail {
    font-size: 11px;
    color: var(--text-secondary);
  }

  .progress {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 10px;
    border-radius: 5px;
    background: var(--bg-input);
    font-size: 11.5px;
    color: var(--text-secondary);
  }

  .progress-line {
    display: flex;
    align-items: center;
    gap: 7px;
  }

  /* Indeterminate: the backend reports no byte counts for an install, and a bar that pretends to
     know a percentage is worse than one that only says the work is moving. */
  .progress-track {
    position: relative;
    height: 3px;
    overflow: hidden;
    border-radius: 2px;
    background: var(--border-color);
  }

  .progress-bar {
    position: absolute;
    top: 0;
    bottom: 0;
    width: 35%;
    border-radius: 2px;
    background: var(--accent);
    animation: install-progress-slide 1.2s ease-in-out infinite;
  }

  @keyframes install-progress-slide {
    from {
      left: -35%;
    }
    to {
      left: 100%;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .progress-bar {
      animation: none;
      left: 0;
      width: 100%;
      opacity: 0.5;
    }
  }

  .with-icon {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
</style>
