<!-- The right-hand dock for the window-less AI chat door. Mounted once by App and always present;
     visibility is the store's, shared with the top-bar button. It deliberately does not follow
     $sessions: the moment the user connects, the top-bar button is gone by its own rule, and the
     open dock has to stay exactly where it is - quietly replacing it would yank an in-flight
     conversation out from under them. Closing is the panel's own X. -->
<script lang="ts">
  import { aiHomeOpen } from '../../stores/aiHomeState';
  import AIPanel from './AIPanel.svelte';
  import { DEFAULT_AI_HOME_WIDTH, clampAIHomeWidth } from './aiHomeWidth';

  let width = DEFAULT_AI_HOME_WIDTH;
  let isDragging = false;

  // The same shape as the connection sidebar's resizer: listeners on the window rather than the
  // handle, so a fast drag that outruns the pointer does not drop the gesture. The dock stands at
  // the window's right edge, so the gesture inverts - dragging left widens it.
  function startResize(e: MouseEvent) {
    isDragging = true;
    const startX = e.clientX;
    const startWidth = width;

    function onMouseMove(ev: MouseEvent) {
      width = clampAIHomeWidth(startWidth + (startX - ev.clientX), window.innerWidth);
    }

    function onMouseUp() {
      isDragging = false;
      window.removeEventListener('mousemove', onMouseMove);
      window.removeEventListener('mouseup', onMouseUp);
    }

    window.addEventListener('mousemove', onMouseMove);
    window.addEventListener('mouseup', onMouseUp);
  }

  // A dock measured in pixels has to re-clamp when the window shrinks, or it squeezes the session
  // area out - the same rule the sidebar enforces for itself.
  function clampToWindow() {
    width = clampAIHomeWidth(width, window.innerWidth);
  }
</script>

<svelte:window on:resize={clampToWindow} />

{#if $aiHomeOpen}
  <!-- No sessionId: a chat door with no session binding. It cannot act on an existing session (the
       binding is what authorises that), but it can chat, list saved connections and open one - and
       an open is gated by the allowNewConnections setting, the host key and the confirmation. So
       "connect me to a saved host" works from here once that setting is on. -->
  <div
    class="ai-home-handle"
    on:mousedown={startResize}
    role="separator"
    aria-orientation="vertical"
  ></div>
  <div class="ai-home" class:no-select={isDragging} style="width: {width}px">
    <AIPanel closable on:close={() => aiHomeOpen.set(false)} />
  </div>
{/if}

<style>
  /* The same edge the session view's column splitter uses: a four-pixel accent that answers the
     hover, so the draggable seam is findable without a tooltip hunt. */
  .ai-home-handle {
    width: 4px;
    background: var(--border-color);
    cursor: ew-resize;
    flex-shrink: 0;
    transition: background 0.15s;
  }
  .ai-home-handle:hover { background: var(--accent); }
  .ai-home {
    display: flex;
    flex-direction: column;
    flex-shrink: 0;
    overflow: hidden;
    border-left: 1px solid var(--border-color);
    background: var(--bg-secondary);
  }
  .ai-home.no-select {
    user-select: none;
  }
</style>
