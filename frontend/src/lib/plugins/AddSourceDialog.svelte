<script lang="ts">
  import { t } from '../../i18n/messages';
  // Registering a repository, with the trust decision taken at the same moment.
  //
  // Trust is answered here rather than defaulted and edited later because a repository that exists
  // in an undecided state gets read as trusted by whatever looks at it first. The backend's
  // AddGitHubRepositoryRequest carries both fields for the same reason.
  import { createEventDispatcher } from 'svelte';
  import { AlertTriangle } from 'lucide-svelte';
  import Modal from '../Modal.svelte';
  import BusySpinner from '../BusySpinner.svelte';
  import { isSupportedRepositoryURL } from '../forgeRepo';

  export let show = false;
  export let busy = false;

  const dispatch = createEventDispatcher();

  let url = '';
  let trusted = false;

  $: if (!show) {
    url = '';
    trusted = false;
  }

  $: valid = isSupportedRepositoryURL(url);
  $: showError = url.trim().length > 0 && !valid;

  function submit() {
    if (!valid || busy) return;
    dispatch('add', { url: url.trim(), trusted });
  }

  // While the repository is being checked the dialog cannot be dismissed: the registration runs to
  // completion regardless, and a dialog that vanished mid-check would leave the user unsure whether
  // the source was added.
  function requestClose() {
    if (!busy) dispatch('cancel');
  }
</script>

<Modal title={$t('plugins.sources.addTitle')} {show} on:close={requestClose}>
  <div class="add-body">
    <label class="field">
      <span>{$t('plugins.sources.urlLabel')}</span>
      <input
        type="text"
        disabled={busy}
        bind:value={url}
        placeholder="https://github.com/owner/plugin"
        on:keydown={(e) => e.key === 'Enter' && submit()}
      />
    </label>
    {#if showError}
      <p class="error">{$t('plugins.sources.urlInvalid')}</p>
    {/if}

    <label class="checkbox-row">
      <input type="checkbox" disabled={busy} bind:checked={trusted} />
      {$t('security.plugin.source.trustThis')}
    </label>

    {#if !trusted}
      <div class="banner">
        <AlertTriangle size={14} />
        <span>{$t('security.plugin.source.untrustedNote')}</span>
      </div>
    {/if}

    {#if busy}
      <div class="checking" role="status" aria-live="polite">
        <BusySpinner size={13} />
        <span>{$t('plugins.sources.checkingNote')}</span>
      </div>
    {/if}
  </div>

  <div class="dialog-actions">
    <button class="secondary" disabled={busy} on:click={() => dispatch('cancel')}>{$t('common.cancel')}</button>
    <button class="primary with-icon" disabled={!valid || busy} on:click={submit}>
      {#if busy}<BusySpinner />{$t('plugins.sources.checking')}{:else}{$t('common.add')}{/if}
    </button>
  </div>
</Modal>

<style>
  .add-body {
    display: flex;
    flex-direction: column;
    gap: 10px;
    min-width: 42ch;
    max-width: 56ch;
  }

  .field {
    display: flex;
    flex-direction: column;
    gap: 4px;
    font-size: 12px;
  }

  .error {
    margin: 0;
    font-size: 11px;
    color: var(--danger);
  }

  /* The settings screens style .checkbox-row under .settings-content, which this dialog is not
     inside, so the class arrived here carrying nothing and the box sat hard against its label. */
  .checkbox-row {
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: 12px;
    cursor: pointer;
  }

  .checkbox-row input {
    margin: 0;
    cursor: pointer;
  }

  .banner {
    display: flex;
    align-items: flex-start;
    gap: 7px;
    padding: 8px 10px;
    border-radius: 5px;
    background: rgba(196, 144, 64, 0.14);
    color: var(--warning);
    font-size: 11.5px;
    line-height: 1.45;
  }

  .checking {
    display: flex;
    align-items: center;
    gap: 7px;
    padding: 8px 10px;
    border-radius: 5px;
    background: var(--bg-input);
    color: var(--text-secondary);
    font-size: 11.5px;
  }

  .with-icon {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
</style>
