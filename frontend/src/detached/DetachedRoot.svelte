<script lang="ts">
  // A detached window (ADR-024): the one tab it was handed, drawn with the same views the main
  // window's tiles use, plus the prompts and error dialog a session may raise while it is here.
  import { onMount, onDestroy } from 'svelte';
  import { sessions, vaultUnlocked } from '../stores/appState';
  import { surfaces, resolveTabIn } from '../stores/surfaceState';
  import { localTerminals } from '../stores/localTerminalState';
  import SessionView from '../lib/SessionView.svelte';
  import SurfaceView from '../lib/SurfaceView.svelte';
  import LocalTerminalView from '../lib/LocalTerminalView.svelte';
  import ErrorDialog from '../lib/ErrorDialog.svelte';
  import SessionPassphrasePrompt from '../lib/SessionPassphrasePrompt.svelte';
  import AgentConfirmPrompt from '../lib/AgentConfirmPrompt.svelte';
  import PeerTrustPrompt from '../lib/PeerTrustPrompt.svelte';
  import DetachedHeader from './DetachedHeader.svelte';
  import CloseDialog from './CloseDialog.svelte';
  import { subscribeToEvents } from '../events/subscribe';
  import { applyAppearanceSettings } from '../actions/settingsActions';
  import { connectionProtocols, refreshConnectionProtocols } from '../actions/protocolActions';
  import { hasFilePanel } from '../lib/filePanelCapability';
  import { getRuntime } from '../backend/context';
  import { EVENT_CLOSE_REQUESTED, EVENT_SNAPSHOT_REQUESTED, getDetachedControls } from '../backend/detachedContext';
  import { t } from '../i18n/messages';
  import {
    answerSnapshotRequest,
    bootDetachedWindow,
    disconnectAndClose,
    returnToMain,
    watchActivity,
    watchOwnTab,
    type DetachedTab,
  } from '../actions/detachedWindowActions';

  let tab: DetachedTab | null = null;
  let filesCollapsed = false;
  let askClose = false;
  const cleanups: Array<() => void> = [];

  $: resolved = tab ? resolveTabIn($sessions, $surfaces, $localTerminals, tab.tabId) : undefined;
  $: session = resolved?.kind === 'session' ? resolved.session : undefined;
  $: showFilesToggle = !!session && hasFilePanel(session, $connectionProtocols);
  $: title = resolved ? (session?.connectionName ?? tab?.title ?? '') : tab?.title ?? '';

  function listen(event: string, fn: () => void) {
    const off = getRuntime()?.EventsOn(event, fn);
    if (typeof off === 'function') cleanups.push(off);
  }

  onMount(async () => {
    subscribeToEvents();
    void applyAppearanceSettings();
    void refreshConnectionProtocols();
    tab = await bootDetachedWindow();
    if (!tab) {
      await getDetachedControls()?.CloseWindow();
      return;
    }
    const id = tab.tabId;
    listen(EVENT_SNAPSHOT_REQUESTED, () => void answerSnapshotRequest(id));
    listen(EVENT_CLOSE_REQUESTED, () => (askClose = true));
    cleanups.push(watchOwnTab(id));
    cleanups.push(watchActivity(document));
    // Ready releases the output that arrived while the tab travelled. The views are mounted by
    // now, and anything they have not consumed yet waits in the pending buffer behind the screen
    // the snapshot restored.
    await getDetachedControls()?.Ready();
  });

  onDestroy(() => cleanups.forEach((off) => off()));
</script>

<div class="detached-window">
  {#if tab && resolved}
    <DetachedHeader {title} {showFilesToggle} bind:filesCollapsed on:return={() => void returnToMain()} />
    <div class="detached-body">
      {#if resolved.kind === 'session'}
        <SessionView session={resolved.session} active={true} {filesCollapsed} />
      {:else if resolved.kind === 'local'}
        <LocalTerminalView terminal={resolved.local} active={true} />
      {:else}
        <SurfaceView surface={resolved.surface} active={true} />
      {/if}
    </div>
  {/if}
  {#if !$vaultUnlocked && tab}
    <div class="locked-cover">{$t('detached.locked')}</div>
  {/if}
</div>

<CloseDialog
  show={askClose}
  on:cancel={() => (askClose = false)}
  on:return={() => {
    askClose = false;
    void returnToMain();
  }}
  on:disconnect={() => {
    askClose = false;
    if (tab) void disconnectAndClose(tab.tabId);
  }}
/>
<PeerTrustPrompt />
<SessionPassphrasePrompt />
<AgentConfirmPrompt />
<ErrorDialog />

<style>
  .detached-window {
    position: fixed;
    inset: 0;
    display: flex;
    flex-direction: column;
    background: var(--bg-primary);
  }
  .detached-body {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    overflow: hidden;
  }
  .locked-cover {
    position: absolute;
    inset: 0;
    z-index: 50;
    display: flex;
    align-items: center;
    justify-content: center;
    padding: 24px;
    background: var(--bg-primary);
    color: var(--text-secondary);
    font-size: 13px;
    text-align: center;
  }
</style>
