<script lang="ts">
  // The Connection panel in its nothing-selected state, so the sidebar shows the panel the app is
  // about at startup instead of an empty strip. While it is the only thing in the details slot,
  // the Sidebar :has() rule gives it half the column and the hint sits centered in that window.
  // The sidebar keeps one details slot: this yields it to the discovery-node panel exactly like
  // the real editor does, and the close button carries the same position and meaning.
  import { Monitor, X } from 'lucide-svelte';
  import { t } from '../../i18n/messages';
  import { connections, detailsConnection } from '../../stores/appState';
  import { nodeDetailsTarget } from '../../stores/nodeDetailsState';
  import { placeholderVisible } from './placeholderState';

  // Closing the empty panel means "not now": it is armed again on the next start, and it must not
  // pop back the moment the selection later turns empty - a close that un-closes itself is a lie.
  // Sidebar mounts this component unconditionally, so this state lives as long as the run.
  let dismissed = false;
  // Once the real connection panel has opened, the invitation has been answered: closing that
  // panel hands the slot to nothing, not back to the placeholder - the connection the user
  // opened replaces it for the rest of the session.
  let engaged = false;
  $: if ($detailsConnection) engaged = true;
</script>

{#if placeholderVisible({ dismissed, engaged, hasDetails: !!$detailsConnection, hasNodeTarget: !!$nodeDetailsTarget })}
  <div class="connection-placeholder">
    <div class="panel-header">
      <span>{$t('connection.header')}</span>
      <button type="button" class="panel-close-btn" title={$t('common.close')} on:click={() => (dismissed = true)}>
        <X size={14} />
      </button>
    </div>
    <div class="placeholder-body">
      <!-- The same glyph the tree puts on a connection row, at placeholder scale: the hint is
          "pick one of those". -->
      <span class="placeholder-icon"><Monitor size={28} /></span>
      {#if $connections.length === 0}
        <p>{$t('welcome.noConnections')}</p>
      {:else}
        <p>{$t('connection.selectHint')}</p>
      {/if}
    </div>
  </div>
{/if}

<style>
  .connection-placeholder {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    border-top: 1px solid var(--border-color);
    max-height: var(--sidebar-bottom-max, 55vh);
  }

  .placeholder-body {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    flex: 1;
    min-height: 0;
    gap: 10px;
    padding: 16px 12px;
    overflow-y: auto;
  }

  .placeholder-icon {
    color: var(--text-secondary);
    opacity: 0.3;
  }

  .placeholder-body p {
    margin: 0;
    font-size: 12px;
    color: var(--text-secondary);
    text-align: center;
  }

  /* Same button the editor header shows, so the close sits at the same spot in both states. */
  .panel-close-btn {
    display: inline-flex;
    align-items: center;
    justify-content: center;
    background: none;
    border: none;
    padding: 2px 4px;
    cursor: pointer;
    color: var(--text-secondary);
    border-radius: 2px;
    flex-shrink: 0;
  }

  .panel-close-btn:hover {
    color: var(--danger);
  }
</style>
