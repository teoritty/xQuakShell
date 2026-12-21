<script lang="ts">
  import { t } from '../../i18n/messages';
  import { ChevronsDownUp, ChevronsUpDown, Download, FolderPlus, Loader2, MonitorDot, RefreshCw, SquareTerminal } from 'lucide-svelte';
  import { openLocalTerminal } from '../../actions/localTerminalActions';
  import { refreshPings } from '../../api/connections';
  import { pingResults, pingRunning } from '../../stores/appState';
  import type { MenuAnchorRect } from '../clampMenuPosition';
  import './remoteTreeShared.css';

  // openLocalTerminal is imported rather than taken as a prop, unlike every other action here.
  // It needs no tree context - no target folder, no selection - so threading it through
  // RemoteTree.svelte would add wiring to a file that is already over its size baseline and may
  // not grow, in exchange for nothing this button would use.
  // refreshPings follows the same reasoning: nothing about the tree feeds it and nothing comes
  // back from it - the new answers arrive as PingUpdated events on their own.
  export let onNewConnection: () => void;
  export let onNewFolder: () => void;
  /** Receives the button's rect so the menu can anchor to it. */
  export let onImport: (anchor: MenuAnchorRect) => void;
  export let onExpandAll: () => void;
  export let onCollapseAll: () => void;
  /** Reflected into aria-expanded so the trigger announces the menu state. */
  export let importMenuOpen = false;

  function handleImport(e: MouseEvent) {
    const rect = (e.currentTarget as HTMLElement).getBoundingClientRect();
    onImport({ left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom });
  }

  function handleRefreshPings() {
    if ($pingRunning) return;
    // The spin starts at the click, not when the backend's bracket event lands:
    // an automatic cycle can still be mid-flight, and the queued manual cycle's
    // start event only fires once that queue is adopted. The wait is real from
    // the click, so the feedback is real from the click too.
    pingRunning.set(true);
    // Emptying the results puts every row back to its pre-result spinner, so the manual
    // cycle looks and behaves like the startup one; answers stream back in per host.
    pingResults.set(new Map());
    void refreshPings();
  }
</script>

<div class="tree-toolbar">
  <button class="toolbar-btn" on:click={onNewConnection} title={$t('tree.action.newConnection')}>
    <MonitorDot size={14} />
  </button>
  <button class="toolbar-btn" on:click={onNewFolder} title={$t('tree.action.newFolder')}>
    <FolderPlus size={14} />
  </button>
  <button
    class="toolbar-btn"
    on:click={() => void openLocalTerminal()}
    title={$t('tree.action.newLocalTerminal')}
  >
    <SquareTerminal size={14} />
  </button>
  <button
    class="toolbar-btn"
    on:click|stopPropagation={handleImport}
    title={$t('tree.action.import')}
    aria-haspopup="menu"
    aria-expanded={importMenuOpen}
  >
    <Download size={14} />
  </button>
  <div class="toolbar-spacer"></div>
  <button
    class="toolbar-btn"
    disabled={$pingRunning}
    aria-busy={$pingRunning}
    on:click={handleRefreshPings}
    title={$t($pingRunning ? 'tree.pinging' : 'tree.action.refreshPings')}
  >
    {#if $pingRunning}
      <span class="ping-spin"><Loader2 size={14} /></span>
    {:else}
      <RefreshCw size={14} />
    {/if}
  </button>
  <button class="toolbar-btn" on:click={onExpandAll} title={$t('tree.action.expandAll')}>
    <ChevronsUpDown size={14} />
  </button>
  <button class="toolbar-btn" on:click={onCollapseAll} title={$t('tree.action.collapseAll')}>
    <ChevronsDownUp size={14} />
  </button>
</div>
