<script lang="ts">
  // The line under the Plugins toolbar that answers "did that work?": an error, a confirmation, or
  // a note that an install is being prepared.
  //
  // An install or a new repository otherwise ends with a dialog quietly closing, which reads the
  // same as a failure nobody reported. An error stays until dismissed because there is something to
  // act on; a confirmation fades on its own because there is not.
  import { onDestroy } from 'svelte';
  import { CheckCircle2 } from 'lucide-svelte';
  import BusySpinner from '../BusySpinner.svelte';
  import { t } from '../../i18n/messages';

  export let errorMessage = '';
  export let noticeMessage = '';
  /** True while a local folder or bundle is previewed, before its consent screen can open. */
  export let preparing = false;

  const NOTICE_MS = 6000;
  let fadeTimer: ReturnType<typeof setTimeout> | undefined;

  // Restarted on every new message, so a second install's confirmation gets its full time on
  // screen instead of inheriting whatever was left of the first one's.
  $: scheduleFade(noticeMessage);

  function scheduleFade(message: string) {
    clearTimeout(fadeTimer);
    if (message) fadeTimer = setTimeout(() => (noticeMessage = ''), NOTICE_MS);
  }

  onDestroy(() => clearTimeout(fadeTimer));
</script>

{#if errorMessage}
  <div class="banner error">
    <span class="text">{errorMessage}</span>
    <button class="ghost dismiss" on:click={() => (errorMessage = '')}>{$t('common.dismiss')}</button>
  </div>
{:else if noticeMessage}
  <div class="banner notice" role="status">
    <CheckCircle2 size={14} />
    <span class="text">{noticeMessage}</span>
    <button class="ghost dismiss" on:click={() => (noticeMessage = '')}>{$t('common.dismiss')}</button>
  </div>
{/if}

{#if preparing}
  <div class="banner progress" role="status" aria-live="polite">
    <BusySpinner size={13} />
    <span class="text">{$t('plugins.install.preparing')}</span>
  </div>
{/if}

<style>
  .banner {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 10px;
    padding: 7px 10px;
    border-radius: 5px;
    font-size: 11.5px;
  }

  .error {
    background: rgba(197, 80, 80, 0.14);
    color: var(--danger);
  }

  .notice {
    background: rgba(90, 158, 94, 0.14);
    color: var(--success);
  }

  .progress {
    background: var(--bg-input);
    color: var(--text-secondary);
  }

  .text {
    flex: 1;
  }

  .dismiss {
    font-size: 11px;
    padding: 2px 6px;
  }
</style>
