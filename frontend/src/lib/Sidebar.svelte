<script lang="ts">
  import RemoteTree from './RemoteTree.svelte';
  import ConnectionDetails from './ConnectionDetails.svelte';
  import ConnectionDetailsPlaceholder from './connectionDetails/ConnectionDetailsPlaceholder.svelte';
  import ContributionHost from './ContributionHost.svelte';
  import DiscoveryNodeDetails from './DiscoveryNodeDetails.svelte';
  import VaultMoveDialog from './remoteTree/VaultMoveDialog.svelte';
  import { clampSidebarWidth, MIN_SIDEBAR_WIDTH } from './sidebarWidth';
  import { clampPanelHeight } from './sidebarPanelHeight';
  import TerminalSearchPanel from './terminalTools/TerminalSearchPanel.svelte';
  import { terminalSearch } from '../stores/terminalSearch';

  let width = MIN_SIDEBAR_WIDTH;
  let isDragging = false;

  // null until the user drags, and that is the whole of the default: with the variable unset the
  // panels fall back to the 55vh they have always had, including its habit of following the window.
  // Storing a number up front would freeze that behaviour at whatever the window happened to be.
  let panelHeight: number | null = null;
  let bottomEl: HTMLDivElement;

  // The same shape as the session view's file-column resizer: listeners on the window rather than
  // the handle, so a fast drag that outruns the pointer does not drop the gesture on the way out.
  function startResize(e: MouseEvent) {
    isDragging = true;
    const startX = e.clientX;
    const startWidth = width;

    function onMouseMove(ev: MouseEvent) {
      width = clampSidebarWidth(startWidth + (ev.clientX - startX), window.innerWidth);
    }

    function onMouseUp() {
      isDragging = false;
      window.removeEventListener('mousemove', onMouseMove);
      window.removeEventListener('mouseup', onMouseUp);
      // The terminal sizes itself off its container and only remeasures on this event, so without
      // it the columns move and the terminal keeps rendering at the width it had before.
      window.dispatchEvent(new Event('resize'));
    }

    window.addEventListener('mousemove', onMouseMove);
    window.addEventListener('mouseup', onMouseUp);
  }

  // Dragging the panel's top edge upward makes it taller, so the delta is subtracted. The starting
  // point is the panel's measured height rather than `panelHeight`, which is null until the first
  // drag - without measuring, that first drag would jump from the 55vh default to wherever the
  // pointer happened to be.
  function startPanelResize(e: MouseEvent) {
    isDragging = true;
    const startY = e.clientY;
    const startHeight = bottomEl?.getBoundingClientRect().height ?? 0;

    function onMouseMove(ev: MouseEvent) {
      panelHeight = clampPanelHeight(startHeight - (ev.clientY - startY), window.innerHeight);
    }

    function onMouseUp() {
      isDragging = false;
      window.removeEventListener('mousemove', onMouseMove);
      window.removeEventListener('mouseup', onMouseUp);
    }

    window.addEventListener('mousemove', onMouseMove);
    window.addEventListener('mouseup', onMouseUp);
  }

  // A width in pixels does not follow the window the way the flex-ratio splits do, so shrinking the
  // window would otherwise leave a sidebar wider than the ceiling that was in force when it was set.
  // The panel ceiling has the same problem once it has been dragged, and none before that, which is
  // why the null is preserved rather than resolved to a number here.
  function clampToWindow() {
    width = clampSidebarWidth(width, window.innerWidth);
    if (panelHeight !== null) {
      panelHeight = clampPanelHeight(panelHeight, window.innerHeight);
    }
  }
</script>

<svelte:window on:resize={clampToWindow} />

<div
  class="sidebar"
  class:no-select={isDragging}
  style="width: {width}px{panelHeight === null ? '' : `; --sidebar-bottom-max: ${panelHeight}px`}"
>
  <!-- Terminal search takes the sidebar over while it is open. The tree and its panels stay
       mounted underneath, hidden, so closing the search returns to the same expanded folders, the
       same scroll position and the same selection rather than a freshly collapsed tree. -->
  {#if $terminalSearch.open}
    <TerminalSearchPanel />
  {/if}
  <div class="sidebar-main" class:hidden={$terminalSearch.open}>
  <RemoteTree />
  <!-- One height for whatever is showing down here, rather than one per panel. Only one of these is
       ever open - selecting a discovery node clears the connection selection and the other way
       round - so a per-panel height would make the boundary jump as the selection changed. -->
  <div class="sidebar-bottom" bind:this={bottomEl}>
    <div
      class="panel-resizer"
      on:mousedown={startPanelResize}
      role="separator"
      aria-orientation="horizontal"
    ></div>
    <ConnectionDetails />
    <ConnectionDetailsPlaceholder />
    <DiscoveryNodeDetails />
    <ContributionHost />
  </div>
  </div>
</div>
<div
  class="sidebar-handle"
  on:mousedown={startResize}
  role="separator"
  aria-orientation="vertical"
></div>

<VaultMoveDialog />

<style>
  .sidebar {
    display: flex;
    flex-direction: column;
    min-width: 280px;
    background: var(--bg-secondary);
    border-right: 1px solid var(--border-color);
    overflow: hidden;
    flex-shrink: 0;
  }

  .sidebar-main {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
  }

  .sidebar-main.hidden {
    display: none;
  }

  .sidebar.no-select {
    user-select: none;
  }

  /* Holds whichever detail panel is open. It has no size of its own: the panels are content-sized
     and cap themselves at --sidebar-bottom-max, so an empty block is genuinely zero tall and the
     tree keeps the whole sidebar. */
  .sidebar-bottom {
    display: flex;
    flex-direction: column;
    flex-shrink: 0;
    min-height: 0;
  }

  /* Both connection states share this ceiling - the placeholder and the editor. Swapping the hint
     for the form on the first tree click, and back when nothing is selected again, must not move
     the boundary: the two panels are the same panel at the same height. The tree already flexes
     at 1 1 0, and so does this block, so the hint window is the app's invitation at startup rather
     than a strip under the tree. The dragged ceiling is applied to the block as well, otherwise a
     small dragged panel would leave the stretched block half background. Older WebKitGTK ignores
     :has(), and the panels keep their content-sizing. */
  .sidebar-bottom:has(:global(.connection-details), :global(.connection-placeholder)) {
    flex: 1 1 0;
    max-height: calc(var(--sidebar-bottom-max, 55vh) + 4px);
  }

  .panel-resizer {
    height: 4px;
    background: var(--border-color);
    cursor: ns-resize;
    flex-shrink: 0;
    transition: background 0.15s;
  }

  .panel-resizer:hover { background: var(--accent); }

  /* Asks whether a panel actually rendered rather than restating the conditions that decide it -
     a copy of that rule on the component side would drift, and the drifted copy would leave a
     handle that resizes nothing. On a WebKitGTK older than 2.40 :has() does not match and the
     handle simply stays visible; it still drags a ceiling, so nothing breaks. */
  .sidebar-bottom:not(
      :has(
        :global(.connection-details), :global(.connection-placeholder),
        :global(.node-details), :global(.plugin-webview-panel)
      )
    )
    > .panel-resizer {
    display: none;
  }

  .sidebar-handle {
    width: 4px;
    background: var(--border-color);
    cursor: ew-resize;
    flex-shrink: 0;
    transition: background 0.15s;
  }

  .sidebar-handle:hover { background: var(--accent); }
</style>
