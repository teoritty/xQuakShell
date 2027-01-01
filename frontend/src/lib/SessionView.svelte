<script lang="ts">
  import { t } from '../i18n/messages';
  import Terminal from './Terminal.svelte';
  import { sessionTerminalIO } from '../terminal/sessionTerminalIO';
  import SessionEmbedPanel from './SessionEmbedPanel.svelte';
  import FileTree from './FileTree.svelte';
  import LocalFileTree from './LocalFileTree.svelte';
  import TransferPanel from './TransferPanel.svelte';
  import { onDestroy, onMount } from 'svelte';
  import type { Session } from '../stores/appState';
  import { closeSession } from '../actions/sessionActions';
  import { reconnectNow, stopAutoReconnect } from '../actions/reconnectActions';
  import { reconnectCountdowns } from '../stores/reconnectState';
  import { registerSnapshotSource, takeStagedPath } from '../terminal/tabSnapshot';
  import { secondsRemaining } from './reconnect/reconnectPolicy';
  import { connectionProtocols } from '../actions/protocolActions';
  import { hasFilePanel } from './filePanelCapability';
  import AIPanel from './ai/AIPanel.svelte';
  import { handoverAIHomeTo } from '../stores/aiHomeState';
  import { openAIPanelFor, closeAIPanel } from '../stores/aiPanelState';
  import { Loader2, XCircle, Circle } from 'lucide-svelte';

  export let session: Session;
  export let active: boolean = false;
  /** When true, the tile has collapsed its right column - the file browser or the AI chat. */
  export let filesCollapsed: boolean = false;
  /**
   * When true the right column carries the AI panel. The two are mutually exclusive by
   * construction — the AI column is chosen first — and both yield to `filesCollapsed`: the
   * header's collapse button is a switch for the whole right ear, chat included. This
   * component never writes that flag; a chat that arrives while it is set is shown by the
   * tile borrowing the un-collapse and handing it back on leave, so closing the panel
   * brings back exactly the layout the user had.
   */
  export let aiOpen: boolean = false;

  // A connection made while the window-less chat dock was open takes this session over: the dock
  // closes and the chat continues here, in the AI column over the file browser, under the same
  // chat id - the conversation moves, nothing resets. The first session mounted wins; the panel
  // flag is a store now, so this writes it directly instead of asking the tile to.
  onMount(() => {
    if (handoverAIHomeTo(session.sessionId)) openAIPanelFor(session.sessionId);
  });

  // Rebuilt when the session changes, so the terminal is never wired to the previous tab's id.
  $: sessionIO = sessionTerminalIO(session.sessionId);

  // A moved tab carries the directories its file panes had open. The panes bind currentPath, so
  // this component publishes both into the snapshot and seeds the local pane's back before it
  // mounts; the remote pane takes its staged path itself, at the moment the readiness latch fires.
  let remotePanePath = '';
  let localPanePath = takeStagedPath(session.sessionId, 'localPane');
  const offRemotePaneSnap = registerSnapshotSource(session.sessionId, 'remotePane', async () => ({ path: remotePanePath }));
  const offLocalPaneSnap = registerSnapshotSource(session.sessionId, 'localPane', async () => ({ path: localPanePath }));


  let splitRatio = 70;
  let isDragging = false;
  let fileSplitRatio = 50;
  let fileDragging = false;

  $: protocols = $connectionProtocols;
  // Session supports a remote file browser (capability).
  $: showFilePanel = hasFilePanel(session, protocols);
  // Whether the file column is actually shown right now (capability minus the
  // per-tile collapse). The Transfers bar stays tied to the capability below.
  $: filesVisible = showFilePanel && !filesCollapsed;

  function startHResize(e: MouseEvent) {
    isDragging = true;
    const container = (e.target as HTMLElement).closest('.session-content') as HTMLElement;
    const startX = e.clientX;
    const startRatio = splitRatio;
    const containerWidth = container.getBoundingClientRect().width;

    function onMouseMove(ev: MouseEvent) {
      const delta = ev.clientX - startX;
      const newRatio = startRatio + (delta / containerWidth) * 100;
      splitRatio = Math.max(30, Math.min(85, newRatio));
    }

    function onMouseUp() {
      isDragging = false;
      window.removeEventListener('mousemove', onMouseMove);
      window.removeEventListener('mouseup', onMouseUp);
      window.dispatchEvent(new Event('resize'));
    }

    window.addEventListener('mousemove', onMouseMove);
    window.addEventListener('mouseup', onMouseUp);
  }

  function startVResize(e: MouseEvent) {
    fileDragging = true;
    const container = (e.target as HTMLElement).closest('.files-column') as HTMLElement;
    const startY = e.clientY;
    const startRatio = fileSplitRatio;
    const containerHeight = container.getBoundingClientRect().height;

    function onMouseMove(ev: MouseEvent) {
      const delta = ev.clientY - startY;
      const newRatio = startRatio + (delta / containerHeight) * 100;
      fileSplitRatio = Math.max(20, Math.min(80, newRatio));
    }

    function onMouseUp() {
      fileDragging = false;
      window.removeEventListener('mousemove', onMouseMove);
      window.removeEventListener('mouseup', onMouseUp);
      window.dispatchEvent(new Event('resize'));
    }

    window.addEventListener('mousemove', onMouseMove);
    window.addEventListener('mouseup', onMouseUp);
  }

  $: countdown = $reconnectCountdowns[session.sessionId];
  let now = Date.now();
  let tick: ReturnType<typeof setInterval> | null = null;
  // Repaints the countdown only while one is showing. The deadline in the store is the truth; a
  // late tick can delay the digit, never make it wrong.
  $: if (countdown && !tick) {
    now = Date.now();
    tick = setInterval(() => (now = Date.now()), 250);
  }
  $: if (!countdown && tick) {
    clearInterval(tick);
    tick = null;
  }
  onDestroy(() => {
    if (tick) clearInterval(tick);
    offRemotePaneSnap();
    offLocalPaneSnap();
  });
</script>

<div class="session-view" class:visible={active}>
  <!--
    The chat column belongs to the session, not to the terminal: an embed session (RDP and other
    connector desktops) has no terminal, and a chat that only existed in the terminal branch
    vanished the moment the assistant opened a connection for the user - the answer they asked for
    hid the question they asked it with. One snippet keeps both bodies spelling the split the same
    way.
  -->
  {#snippet aiColumn()}
    {#if aiOpen && !filesCollapsed}
    <div
      class="split-handle-h"
      on:mousedown={startHResize}
      role="separator"
      aria-orientation="vertical"
    ></div>
    <div class="ai-column" style="flex: {100 - splitRatio}">
      <AIPanel
        sessionId={session.sessionId}
        localRoot={localPanePath}
        filesToggle={showFilePanel}
        on:files={() => closeAIPanel()}
      />
    </div>
    {/if}
  {/snippet}
  {#if session.state === 'error'}
    <div class="session-status error">
      <div class="status-icon"><XCircle size={28} /></div>
      <div class="status-text">{$t('session.connectionError', { message: session.errorMessage })}</div>
      {#if countdown}
        <div class="status-hint">{$t('session.reconnectAttempt', { attempt: countdown.attempt })}</div>
      {/if}
      <div class="status-actions">
        <button class="primary reconnect-button" on:click={() => reconnectNow(session.sessionId)}>
          {#if countdown}
            <span class="reconnect-spinner" aria-hidden="true"><Loader2 size={14} /></span>
            {$t('session.reconnectIn', { seconds: secondsRemaining(countdown.deadline, now) })}
          {:else}
            {$t('session.reconnect')}
          {/if}
        </button>
        {#if countdown}
          <button class="secondary" on:click={() => stopAutoReconnect(session.sessionId)}>{$t('session.reconnectStop')}</button>
        {/if}
        <button class="secondary" on:click={() => closeSession(session.sessionId)}>{$t('common.close')}</button>
      </div>
    </div>
  {:else if session.surface === 'embed' && session.embed}
    <!--
      An embed session becomes interactive at session.registerEmbed, while it is
      still 'connecting': the iframe must mount now so the plugin's browser-facing
      handshake (rfb Frontshake over the embed-stream channel) can complete and
      drive the session to 'ready'. Gating the panel on state === 'ready' deadlocks
      — the plugin only reaches 'ready' after that handshake, which needs the very
      browser this panel hosts. Error takes precedence above; everything else falls
      through to the terminal/connecting states below.
    -->
    <div class="session-content">
      <div class="embed-area" style="flex: {aiOpen && !filesCollapsed ? splitRatio : 100}">
        <SessionEmbedPanel {session} {active} />
      </div>
      {@render aiColumn()}
    </div>
  {:else if session.state === 'connecting'}
    <div class="session-status">
      <div class="status-icon spinning"><Loader2 size={28} /></div>
      <div class="status-text">{$t('session.connecting', { name: session.connectionName })}</div>
    </div>
  {:else if session.state === 'ready'}
    <div class="session-content" class:no-select={isDragging || fileDragging} class:terminal-only={!filesVisible}>
      <!-- Yielding by splitRatio has to cover the AI column too: with the files column hidden, a
           flex:100 here no longer spells the ratio the drag sets - the AI panel would trail the
           handle instead of following it. -->
      <div class="terminal-area" style="flex: {(filesVisible || (aiOpen && !filesCollapsed)) ? splitRatio : 100}">
        {#key session.sessionId}
          <Terminal io={sessionIO} {active} />
        {/key}
      </div>
      {@render aiColumn()}
      {#if !aiOpen && filesVisible}
      <div
        class="split-handle-h"
        on:mousedown={startHResize}
        role="separator"
        aria-orientation="vertical"
      ></div>
      <div class="files-column" style="flex: {100 - splitRatio}">
        <div class="remote-files" style="flex: {fileSplitRatio}">
          <FileTree sessionId={session.sessionId} bind:currentPath={remotePanePath} />
        </div>
        <div
          class="split-handle-v"
          on:mousedown={startVResize}
          role="separator"
          aria-orientation="horizontal"
        ></div>
        <div class="local-files" style="flex: {100 - fileSplitRatio}">
          <LocalFileTree bind:currentPath={localPanePath} />
        </div>
      </div>
      {/if}
    </div>
    {#if showFilePanel}
    <TransferPanel sessionId={session.sessionId} />
    {/if}
  {:else}
    <div class="session-status">
      <div class="status-icon"><Circle size={28} /></div>
      <div class="status-text">{$t('session.closed')}</div>
    </div>
  {/if}
</div>

<style>
  .session-view {
    display: none;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    overflow: hidden;
  }

  .session-view.visible {
    display: flex;
  }

  .session-status {
    display: flex;
    flex-direction: column;
    align-items: center;
    justify-content: center;
    gap: 12px;
    flex: 1;
    padding: 32px;
  }

  .session-status.error {
    color: var(--danger);
  }

  .status-icon {
    color: var(--text-secondary);
  }

  .status-icon.spinning :global(svg) {
    animation: spin 1s linear infinite;
  }

  @keyframes spin {
    from { transform: rotate(0deg); }
    to { transform: rotate(360deg); }
  }

  .session-status.error .status-icon {
    color: var(--danger);
  }

  .status-text {
    font-size: 14px;
    color: var(--text-secondary);
    text-align: center;
    max-width: 400px;
  }

  .status-actions {
    display: flex;
    gap: 12px;
    margin-top: 8px;
  }

  .status-hint {
    font-size: 12px;
    color: var(--text-secondary);
  }

  .reconnect-button {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    /* The digit changes every second; tabular figures stop the button from twitching in width. */
    font-variant-numeric: tabular-nums;
  }

  .reconnect-spinner {
    display: inline-flex;
  }

  .reconnect-spinner :global(svg) {
    animation: spin 1s linear infinite;
  }

  .session-content {
    display: flex;
    flex-direction: row;
    flex: 1;
    min-height: 0;
    overflow: hidden;
  }

  .session-content.no-select {
    user-select: none;
  }

  .terminal-area {
    display: flex;
    flex-direction: column;
    min-width: 200px;
    min-height: 0;
    width: 100%;
    overflow: hidden;
  }

  .embed-area {
    display: flex;
    flex-direction: column;
    min-width: 200px;
    min-height: 0;
    width: 100%;
    overflow: hidden;
  }

  .split-handle-h {
    width: 4px;
    background: var(--border-color);
    cursor: ew-resize;
    flex-shrink: 0;
    transition: background 0.15s;
  }

  .split-handle-h:hover { background: var(--accent); }

  .files-column {
    display: flex;
    flex-direction: column;
    min-width: 180px;
    min-height: 0;
    overflow: hidden;
    border-left: 1px solid var(--border-color);
  }

  .ai-column {
    display: flex;
    flex-direction: column;
    min-width: 220px;
    min-height: 0;
    overflow: hidden;
    border-left: 1px solid var(--border-color);
  }

  .remote-files,
  .local-files {
    display: flex;
    flex-direction: column;
    min-height: 0;
    overflow: hidden;
  }

  .split-handle-v {
    height: 4px;
    background: var(--border-color);
    cursor: ns-resize;
    flex-shrink: 0;
    transition: background 0.15s;
  }

  .split-handle-v:hover { background: var(--accent); }
</style>
