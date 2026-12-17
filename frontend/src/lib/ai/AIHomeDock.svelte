<!-- The right-hand dock for the window-less AI chat door. Mounted once by App and always present;
     visibility is the store's, shared with the top-bar button. It deliberately does not follow
     $sessions: the moment the user connects, the top-bar button is gone by its own rule, and the
     open dock has to stay exactly where it is - quietly replacing it would yank an in-flight
     conversation out from under them. Closing is the panel's own X. -->
<script lang="ts">
  import { aiHomeOpen } from '../../stores/aiHomeState';
  import AIPanel from './AIPanel.svelte';
</script>

{#if $aiHomeOpen}
  <!-- No sessionId: a chat door with no session binding. It cannot act on an existing session (the
       binding is what authorises that), but it can chat, list saved connections and open one - and
       an open is gated by the allowNewConnections setting, the host key and the confirmation. So
       "connect me to a saved host" works from here once that setting is on. -->
  <div class="ai-home">
    <AIPanel closable on:close={() => aiHomeOpen.set(false)} />
  </div>
{/if}

<style>
  .ai-home {
    display: flex;
    flex-direction: column;
    width: 360px;
    min-width: 280px;
    overflow: hidden;
    border-left: 1px solid var(--border-color);
    background: var(--bg-secondary);
  }
</style>
