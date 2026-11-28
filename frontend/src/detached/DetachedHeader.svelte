<script lang="ts">
  // The strip above a detached tab: its title, the file-panel toggle where the protocol has a file
  // browser, and the way back. It stands where the tile header's buttons stand in the main window,
  // so the return button is found where the detach button was.
  import { createEventDispatcher } from 'svelte';
  import { PanelRightClose, PanelRightOpen, Undo2 } from 'lucide-svelte';
  import { t } from '../i18n/messages';

  export let title = '';
  export let showFilesToggle = false;
  export let filesCollapsed = false;

  const dispatch = createEventDispatcher();
</script>

<div class="detached-header">
  <span class="detached-title">{title}</span>
  {#if showFilesToggle}
    <button
      class="header-action"
      title={filesCollapsed ? $t('tiles.showFiles') : $t('tiles.hideFiles')}
      on:click={() => (filesCollapsed = !filesCollapsed)}
    >
      {#if filesCollapsed}<PanelRightOpen size={18} />{:else}<PanelRightClose size={18} />{/if}
    </button>
  {/if}
  <button class="header-action" title={$t('detached.returnToMain')} on:click={() => dispatch('return')}>
    <Undo2 size={18} />
  </button>
</div>

<style>
  .detached-header {
    display: flex;
    align-items: stretch;
    flex-shrink: 0;
    min-height: 30px;
    background: var(--bg-tertiary);
    border-bottom: 1px solid var(--border-color);
  }
  .detached-title {
    flex: 1;
    display: flex;
    align-items: center;
    padding: 0 12px;
    min-width: 0;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    font-size: 12px;
    color: var(--text-bright);
  }
  .header-action {
    display: flex;
    align-items: center;
    justify-content: center;
    width: 34px;
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: pointer;
  }
  .header-action:hover {
    color: var(--accent);
    background: var(--bg-hover);
  }
</style>
