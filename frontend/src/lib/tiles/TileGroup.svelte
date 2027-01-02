<!-- frontend/src/lib/tiles/TileGroup.svelte -->
<script lang="ts">
  import { t } from '../../i18n/messages';
  import type { TileGroup, Zone, Edge } from './types';
  import { sessions, activeTabId } from '../../stores/appState';
  import SessionView from '../SessionView.svelte';
  import SurfaceView from '../SurfaceView.svelte';
  import LocalTerminalView from '../LocalTerminalView.svelte';
  import { surfaces, resolveTabIn, type Tab } from '../../stores/surfaceState';
  import { localTerminals } from '../../stores/localTerminalState';
  import TileTabBar from './TileTabBar.svelte';
  import TileDropOverlay from './TileDropOverlay.svelte';
  import DetachTabButton from './DetachTabButton.svelte';
  import {
    tileLayout,
    activeTileDrag,
    splitOutTile,
    moveTabToTile,
    reorientTile,
    swapTilesById,
  } from '../../stores/tileLayout';
  import { splitEdges, reorientEdges, isLoneTab } from './operations';
  import { zoneAt } from './dropZones';
  import { isTileTabDrag, readDragPayload } from './dragPayload';
  import { connectionProtocols } from '../../actions/protocolActions';
  import { hasFilePanel } from '../filePanelCapability';
  import {
    collapsedTileFilePanels,
    toggleTileFilePanel,
    setTileFilePanelCollapsed,
    borrowEarForChat,
    returnEarAfterChat,
  } from '../../stores/tileFilePanel';
  import { aiFeatureEnabled, refreshAIFeatureEnabled } from '../../actions/aiActions';
  import { aiPanelOpenFor, openAIPanelFor, closeAIPanel } from '../../stores/aiPanelState';
  import { Combine, PanelRightClose, PanelRightOpen, Sparkles } from 'lucide-svelte';

  export let tile: TileGroup;

  type DropIntent = 'merge' | 'split' | 'reorient' | 'swap';

  let root: HTMLElement;
  let tabBarEl: HTMLElement;
  let zone: Zone | null = null;
  let intent: DropIntent | null = null;
  // True while a drag hovers this tile's tab bar (a merge/add-as-tab target).
  let mergeBar = false;

  // A tab id names a session, a plugin surface (ADR-015) or a local shell. The tile machinery
  // keeps working on opaque ids; only the places that RENDER a tab need to know which it is.
  // Every store is passed in so the compiler sees them as dependencies of this statement.

  /** The keyed-each identity of a tab, whichever kind it is. */
  function tabKey(tab: NonNullable<Tab>): string {
    if (tab.kind === 'session') return tab.session.sessionId;
    if (tab.kind === 'local') return tab.local.id;
    return tab.surface.surfaceId;
  }
  $: tileTabs = tile.tabs
    .map((id) => resolveTabIn($sessions, $surfaces, $localTerminals, id))
    .filter((t): t is NonNullable<Tab> => !!t);

  // Per-tile collapse state for the right-hand column and the header button that toggles it.
  // The column carries the file browser or the AI chat, so one flag - and one button - hides
  // and shows whichever of the two stands there. The button shows only when the active
  // connection actually has a file browser.
  $: collapsed = $collapsedTileFilePanels.has(tile.id);
  $: activeSession = $sessions.find((s) => s.sessionId === tile.activeTabId);
  // Only an SSH session has a file browser; a surface never does, so the toggle stays hidden for
  // one rather than showing a control that would open nothing.
  $: showFilesToggle = !!activeSession && hasFilePanel(activeSession, $connectionProtocols);

  // Which session carries the AI panel lives in aiPanelState, not here: the attachment rules
  // move the panel when a session closes or the active tab changes, and component-local state
  // died with the tile. The chat shares this tile's collapse flag with the file browser - the
  // header button is a switch for the whole right ear - but the flag stays the user's: a chat
  // arriving on a collapsed ear borrows the un-collapse and hands it back when it leaves, so
  // closing it lands them exactly on the layout they set. The borrow reacts to the chat's
  // arrival and departure only: the user's own hide-click leaves the chat bound, and a rule
  // that fired on every render would undo the hide on the spot.
  // Read from the vault per session rather than cached once, so switching AI on in Settings lights
  // the button without restarting the application.
  let aiCheckedSessionId = '';
  $: if (activeSession && activeSession.sessionId !== aiCheckedSessionId) {
    aiCheckedSessionId = activeSession.sessionId;
    void refreshAIFeatureEnabled();
  }
  $: showAIToggle = !!activeSession && $aiFeatureEnabled;

  // A chat bound to this tile's active session but behind the collapsed ear is still the same
  // conversation (its id is per session), just hidden - so showing the ear again brings it back
  // without reopening anything, and closing it must not look like a dead button either.
  $: chatBound = !!activeSession && $aiPanelOpenFor === activeSession.sessionId;
  $: aiChatVisible = chatBound && !collapsed;
  let chatWasBound = false;
  let earBorrowed = false;
  $: if (chatBound !== chatWasBound) {
    if (chatBound) {
      const ear = borrowEarForChat(collapsed);
      earBorrowed = ear.borrowed;
      if (ear.collapse !== null) setTileFilePanelCollapsed(tile.id, ear.collapse);
    } else {
      const restored = returnEarAfterChat(earBorrowed);
      earBorrowed = false;
      if (restored !== null) setTileFilePanelCollapsed(tile.id, restored);
    }
    chatWasBound = chatBound;
  }

  function toggleAIPanel() {
    if (!activeSession) return;
    if ($aiPanelOpenFor !== activeSession.sessionId) {
      openAIPanelFor(activeSession.sessionId);
      return;
    }
    // Bound but hidden behind the collapsed ear: closing a chat nobody can see would be another
    // dead click, so this one shows it instead.
    if (collapsed) setTileFilePanelCollapsed(tile.id, false);
    else closeAIPanel();
  }

  function inRect(el: HTMLElement | undefined, x: number, y: number): boolean {
    if (!el) return false;
    const r = el.getBoundingClientRect();
    return x >= r.left && x <= r.right && y >= r.top && y <= r.bottom;
  }

  // Resolves what a drop at (x,y) would do, given the tile being dragged.
  // Merging is ALWAYS the tab bar, for every configuration; the body is only ever
  // spatial (swap / reorient / split):
  //  - over another tile's TAB BAR       -> merge: add the connection as a tab
  //  - body centre, different tile        -> swap the two WHOLE tiles' positions
  //    (works from any tile — the dragged connection's whole tile is swapped)
  //  - lone connection, body edge         -> reorient the layout
  //  - tab from a multi-tab tile, body edge -> split out a new tile
  function resolve(e: DragEvent): { zone: Zone; intent: DropIntent | null; mergeBar: boolean } {
    const drag = $activeTileDrag;
    if (!drag) return { zone: 'center', intent: null, mergeBar: false };
    const differentTile = drag.sourceTileId !== tile.id;

    // Dropping onto another tile's tab bar merges the connection into it as a tab.
    if (differentTile && inRect(tabBarEl, e.clientX, e.clientY)) {
      return { zone: 'center', intent: 'merge', mergeBar: true };
    }

    const lone = isLoneTab($tileLayout, drag.tabId);
    const edges: Edge[] = lone ? reorientEdges($tileLayout) : splitEdges($tileLayout, tile.id);
    const r = root.getBoundingClientRect();
    const z = zoneAt({ left: r.left, top: r.top, width: r.width, height: r.height }, e.clientX, e.clientY, edges);
    if (z === 'center') {
      // Body centre swaps the dragged connection's whole tile with this tile. Any
      // tile can be swapped with any other, regardless of how many tabs it holds.
      if (!differentTile) return { zone: z, intent: null, mergeBar: false };
      return { zone: z, intent: 'swap', mergeBar: false };
    }
    return { zone: z, intent: lone ? 'reorient' : 'split', mergeBar: false };
  }

  function onDragOver(e: DragEvent) {
    if (!isTileTabDrag(e.dataTransfer)) return; // let OS file drops pass through
    e.preventDefault();
    const res = resolve(e);
    zone = res.intent ? res.zone : null;
    intent = res.intent;
    mergeBar = res.mergeBar;
  }

  function onDragLeave(e: DragEvent) {
    if (!e.relatedTarget || !root.contains(e.relatedTarget as Node)) {
      zone = null;
      intent = null;
      mergeBar = false;
    }
  }

  function onDrop(e: DragEvent) {
    if (!isTileTabDrag(e.dataTransfer)) return;
    e.preventDefault();
    const payload = readDragPayload(e.dataTransfer!);
    const z = zone;
    const act = intent;
    zone = null;
    intent = null;
    mergeBar = false;
    if (!payload || !act) return;
    if (act === 'merge') {
      moveTabToTile(payload.tabId, tile.id);
    } else if (act === 'swap') {
      swapTilesById(payload.tabId, tile.id);
    } else if (act === 'reorient' && z && z !== 'center') {
      reorientTile(payload.tabId, z);
    } else if (act === 'split' && z && z !== 'center') {
      splitOutTile(payload.tabId, tile.id, z);
    }
  }

  function focusTile() {
    // Clicking anywhere in the tile focuses its active tab (keeps global
    // activeTabId — and thus activeTileId — in sync).
    if (tile.activeTabId) activeTabId.set(tile.activeTabId);
  }
</script>

<div
  class="tile-group"
  data-tile-id={tile.id}
  bind:this={root}
  on:dragover={onDragOver}
  on:dragleave={onDragLeave}
  on:drop={onDrop}
  on:mousedown={focusTile}
>
  <div class="tile-chrome" class:merge-target={mergeBar} bind:this={tabBarEl}>
    <div class="tile-tabs">
      <TileTabBar {tile} />
    </div>
    <DetachTabButton tabId={tile.activeTabId} />
    {#if showFilesToggle}
      <button
        class="tile-action"
        title={collapsed ? $t('tiles.showFiles') : $t('tiles.hideFiles')}
        on:click|stopPropagation={() => toggleTileFilePanel(tile.id)}
      >
        {#if collapsed}<PanelRightOpen size={18} />{:else}<PanelRightClose size={18} />{/if}
      </button>
    {/if}
    {#if showAIToggle}
      <button
        class="tile-action"
        title={aiChatVisible ? $t('ai.panel.hide') : $t('ai.panel.show')}
        aria-pressed={aiChatVisible}
        on:click|stopPropagation={toggleAIPanel}
      >
        <Sparkles size={18} />
      </button>
    {/if}
    {#if mergeBar}
      <div class="merge-hint" aria-hidden="true">
        <Combine size={15} />
        <span>{$t('tiles.combine')}</span>
      </div>
    {/if}
  </div>
  <div class="tile-body">
    {#each tileTabs as tab (tabKey(tab))}
      {#if tab.kind === 'session'}
        <SessionView
          session={tab.session}
          active={tile.activeTabId === tab.session.sessionId}
          filesCollapsed={collapsed}
          aiOpen={$aiPanelOpenFor === tab.session.sessionId}
        />
      {:else if tab.kind === 'local'}
        <LocalTerminalView
          terminal={tab.local}
          active={tile.activeTabId === tab.local.id}
        />
      {:else}
        <SurfaceView
          surface={tab.surface}
          active={tile.activeTabId === tab.surface.surfaceId}
        />
      {/if}
    {/each}
  </div>
  <TileDropOverlay
    zone={intent === 'merge' ? null : zone}
    intent={intent === 'merge' ? null : intent}
  />
</div>

<style>
  .tile-group {
    position: relative;
    display: flex;
    flex-direction: column;
    min-width: 0;
    min-height: 0;
    overflow: hidden;
    border: 1px solid var(--border-color);
  }
  .tile-chrome {
    display: flex;
    flex-direction: row;
    align-items: stretch;
    flex-shrink: 0;
    position: relative;
  }
  .tile-tabs {
    display: flex;
    flex: 1 1 auto;
    min-width: 0;
  }
  .tile-tabs :global(.tile-tab-bar) {
    flex: 1;
    min-width: 0;
  }
  /* Per-tile file-panel toggle; matches the tab bar so the top bar reads as one strip. */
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
  /* Highlight the whole tab bar when a drag hovers it: dropping here combines the
     connection into this tile as a tab. */
  .tile-chrome.merge-target {
    outline: 2px solid var(--accent);
    outline-offset: -2px;
  }
  .merge-hint {
    position: absolute;
    inset: 0;
    z-index: 11;
    display: flex;
    align-items: center;
    justify-content: center;
    gap: 7px;
    pointer-events: none;
    background: color-mix(in srgb, var(--accent) 82%, transparent);
    color: var(--text-bright, #fff);
    font-size: 12px;
    font-weight: 600;
    letter-spacing: 0.2px;
    white-space: nowrap;
    overflow: hidden;
  }
  .tile-body {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    overflow: hidden;
  }
</style>
