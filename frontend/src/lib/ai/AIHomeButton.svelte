<!-- The AI chat door for a window-less application. Session windows carry their own toggle in the
     tile header, so this button renders exactly while no connection window exists; opening a
     session removes it and leaves the one in the header. The open flag is a shared store because
     the dock it toggles sits in the layout, not beside this button - and once a session exists the
     button is gone while the dock may stay open, closing through the panel's own X. -->
<script lang="ts">
  import { onMount } from 'svelte';
  import { Sparkles } from 'lucide-svelte';
  import { t } from '../../i18n/messages';
  import { sessions } from '../../stores/appState';
  import { aiHomeOpen } from '../../stores/aiHomeState';
  import { aiFeatureEnabled, refreshAIFeatureEnabled } from '../../actions/aiActions';

  $: available = $sessions.length === 0 && $aiFeatureEnabled;

  // TileGroup refreshes the AI switch when a session mounts; with no windows open this button is
  // the only reader left, so it keeps the master switch current itself, including across a save in
  // the settings dialog - a switch cached at startup would hide the button until restart.
  onMount(() => {
    void refreshAIFeatureEnabled();
    const settingsChanged = () => void refreshAIFeatureEnabled();
    window.addEventListener('app-settings-updated', settingsChanged as EventListener);
    return () => window.removeEventListener('app-settings-updated', settingsChanged as EventListener);
  });
</script>

{#if available}
  <button
    class="ghost home-btn"
    class:active={$aiHomeOpen}
    type="button"
    title={$t('topbar.aiChat')}
    aria-label={$t('topbar.aiChat')}
    aria-pressed={$aiHomeOpen}
    on:click={() => aiHomeOpen.set(!$aiHomeOpen)}
  >
    <Sparkles size={14} />
  </button>
{/if}

<style>
  .home-btn {
    align-self: center;
    padding: 4px 6px;
    border-radius: 2px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
  }
  /* A toggle's pressed state has to be visible, or the second press looks like a dead button. */
  .home-btn.active {
    color: var(--accent);
    background: var(--bg-input);
  }
</style>
