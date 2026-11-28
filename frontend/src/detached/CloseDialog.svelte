<script lang="ts">
  // The question the OS close button asks in a detached window (ADR-024). Closing a window used to
  // be the same as closing its tab; here it must not be, because the X of the wrong window is an
  // easy target and a session is an expensive thing to lose to it.
  import { createEventDispatcher } from 'svelte';
  import Modal from '../lib/Modal.svelte';
  import { t } from '../i18n/messages';

  export let show = false;

  const dispatch = createEventDispatcher();
</script>

<Modal title={$t('detached.close.title')} {show} on:close={() => dispatch('cancel')}>
  <p class="close-message">{$t('detached.close.message')}</p>
  <div class="dialog-actions">
    <button class="secondary" on:click={() => dispatch('cancel')}>{$t('common.cancel')}</button>
    <button class="danger" on:click={() => dispatch('disconnect')}>{$t('detached.close.disconnect')}</button>
    <button class="primary" on:click={() => dispatch('return')}>{$t('detached.close.return')}</button>
  </div>
</Modal>

<style>
  .close-message {
    margin: 0 0 4px;
    max-width: 48ch;
    font-size: 12.5px;
    line-height: 1.5;
  }
</style>
