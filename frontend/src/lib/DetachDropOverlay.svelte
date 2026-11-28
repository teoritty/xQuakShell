<script lang="ts">
  // Shown while a detached window is dragged over the main one (ADR-024): an outline and one line
  // that says what letting go will do. Without it, a window that vanishes into the grid on release
  // would look like a window that crashed.
  import { Undo2 } from 'lucide-svelte';
  import { returnDropHover } from '../stores/detachedTabs';
  import { t } from '../i18n/messages';
</script>

{#if $returnDropHover}
  <div class="detach-drop-overlay" aria-hidden="true">
    <div class="detach-drop-hint">
      <Undo2 size={16} />
      <span>{$t('detached.dropHint')}</span>
    </div>
  </div>
{/if}

<style>
  .detach-drop-overlay {
    position: fixed;
    inset: 0;
    z-index: 2000;
    pointer-events: none;
    outline: 3px solid var(--accent);
    outline-offset: -3px;
    background: color-mix(in srgb, var(--accent) 10%, transparent);
    display: flex;
    align-items: center;
    justify-content: center;
  }
  .detach-drop-hint {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 10px 16px;
    border-radius: 6px;
    background: color-mix(in srgb, var(--accent) 85%, transparent);
    color: var(--text-bright, #fff);
    font-size: 13px;
    font-weight: 600;
  }
</style>
