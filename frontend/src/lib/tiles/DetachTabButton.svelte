<script lang="ts">
  // "Open in separate window" for the tile's active tab (ADR-024). It sits beside the file-panel
  // toggle, so the detached window's "Return to main window" is found in the same spot.
  import { ExternalLink } from 'lucide-svelte';
  import { t } from '../../i18n/messages';
  import { detachTab } from '../../actions/detachActions';

  export let tabId: string;
</script>

{#if tabId}
  <button class="tile-action" title={$t('tiles.detach')} on:click|stopPropagation={() => void detachTab(tabId)}>
    <ExternalLink size={16} />
  </button>
{/if}

<style>
  /* Same box as TileGroup's own .tile-action, which a child component's markup cannot inherit. */
  .tile-action {
    display: flex;
    align-items: center;
    justify-content: center;
    flex-shrink: 0;
    width: 34px;
    border: none;
    border-bottom: 1px solid var(--border-color);
    background: var(--bg-tertiary);
    color: var(--text-secondary);
    cursor: pointer;
    transition: background 0.1s, color 0.1s;
  }
  .tile-action:hover {
    color: var(--accent);
    background: var(--bg-hover);
  }
</style>
