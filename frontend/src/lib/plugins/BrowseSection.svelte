<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import { RefreshCw, Download, ArrowUpCircle } from 'lucide-svelte';
  import PluginCard from './PluginCard.svelte';
  import BusySpinner from '../BusySpinner.svelte';
  import SectionHeading from './SectionHeading.svelte';
  import { buildBrowseGroups, forgeSources, hasUpdate, sourceStatus } from './pluginsView';
  import { defaultReleaseTagForPlugin, githubPluginStatusLabel } from '../pluginDisplay';
  import type { PluginSourceDTO } from '../../api/pluginSources';
  import type { GitHubPluginMetadata } from '../../api/githubPlugins';
  import { t } from '../../i18n/messages';

  export let sources: PluginSourceDTO[] = [];
  export let pluginsBySource: Record<string, GitHubPluginMetadata[]> = {};
  export let errorsBySource: Record<string, string> = {};
  export let loadingSources: Record<string, boolean> = {};
  export let selectedTags: Record<string, string> = {};
  export let query = '';
  export let busyPluginId = '';
  /**
   * The plugin whose install preview is being fetched. The preview reads the release and its
   * manifest over the network before the consent screen can open, and that gap is long enough to
   * look like a click that did nothing.
   */
  export let preparingPluginId = '';

  const dispatch = createEventDispatcher();

  $: repositories = forgeSources(sources);
  $: groups = buildBrowseGroups(sources, pluginsBySource, errorsBySource, loadingSources, query);
  $: updateCount = groups.reduce((n, g) => n + g.plugins.filter(hasUpdate).length, 0);

  function tagFor(plugin: GitHubPluginMetadata): string {
    return selectedTags[plugin.id] ?? defaultReleaseTagForPlugin(plugin);
  }

  // A release with no asset for this host cannot be installed, and saying so on the option itself
  // is what stops a user picking one and only then being refused.
  function tagLabel(release: { tag: string; prerelease: boolean; platformSupported: boolean }): string {
    if (!release.platformSupported) return $t('plugins.release.unsupported', { tag: release.tag });
    return release.prerelease ? $t('plugins.release.prerelease', { tag: release.tag }) : release.tag;
  }

  function chipsFor(plugin: GitHubPluginMetadata) {
    const chips: { label: string; tone: 'good' | 'warn' | 'bad' | 'neutral' }[] = [];
    if (plugin.license) chips.push({ label: plugin.license, tone: 'neutral' });
    if (!plugin.platformSupported) {
      chips.push({ label: $t('plugins.chip.wrongPlatform'), tone: 'bad' });
    }
    if (hasUpdate(plugin)) {
      chips.push({ label: $t('plugins.chip.updateTo', { version: plugin.latestRelease }), tone: 'good' });
    }
    return chips;
  }
</script>

<SectionHeading
  title={$t('plugins.section.browse')}
  subtitle={$t('plugins.browse.subtitle')}
  count={updateCount > 0 ? $t('plugins.count.updates', { count: updateCount }) : ''}
/>

{#if repositories.length === 0}
  <div class="empty">
    <p class="empty-title">{$t('plugins.browse.empty.title')}</p>
    <p class="empty-body">{$t('plugins.browse.empty.body')}</p>
    <button class="secondary" on:click={() => dispatch('goToSources')}>
      {$t('plugins.browse.openSources')}
    </button>
  </div>
{:else if groups.length === 0}
  <p class="no-match">
    {query ? $t('plugins.noMatch', { query }) : $t('plugins.browse.nothingPublished')}
  </p>
{:else}
  {#each groups as group (group.source.id)}
    {@const status = sourceStatus(group.source)}
    <section class="group">
      <header class="group-head">
        <span class="group-name">{group.source.displayName}</span>
        <span class="group-status status-{status.kind}">
          {status.textKey ? $t(status.textKey) : status.text}
        </span>
        <button
          class="ghost icon-btn"
          title={$t('plugins.browse.refreshRepo')}
          disabled={group.loading}
          on:click={() => dispatch('refreshSource', { source: group.source })}
        >
          <RefreshCw size={12} />
        </button>
      </header>

      {#if group.loading}
        <p class="note">{$t('common.loading')}</p>
      {:else if group.error}
        <p class="note error">{group.error}</p>
      {:else}
        <div class="card-list">
          {#each group.plugins as plugin (plugin.id)}
            {@const label = githubPluginStatusLabel(plugin)}
            {@const update = hasUpdate(plugin)}
            <PluginCard
              name={plugin.name}
              version={plugin.version}
              description={plugin.description}
              origin={plugin.author ? `by ${plugin.author}` : ''}
              chips={chipsFor(plugin)}
              status={$t(label.key, label.vars)}
              statusKind={update ? 'warning' : label.kind}
              showDetails={true}
              on:details={() => dispatch('details', { plugin, source: group.source })}
            >
              <svelte:fragment slot="actions">
                {#if plugin.availableReleases?.length > 1}
                  <select
                    class="tag-select"
                    title={$t('plugins.browse.releaseToInstall')}
                    value={tagFor(plugin)}
                    on:change={(e) =>
                      dispatch('selectTag', { pluginId: plugin.id, tag: e.currentTarget.value })}
                  >
                    {#each plugin.availableReleases as release (release.tag)}
                      <option value={release.tag}>{tagLabel(release)}</option>
                    {/each}
                  </select>
                {/if}
                <button
                  class="primary small"
                  disabled={busyPluginId === plugin.id || preparingPluginId !== '' || !plugin.platformSupported}
                  title={plugin.platformSupported ? '' : $t('plugins.browse.noAssetHere')}
                  on:click={() =>
                    dispatch('install', {
                      source: group.source,
                      plugin,
                      releaseTag: tagFor(plugin),
                    })}
                >
                  {#if preparingPluginId === plugin.id}
                    <BusySpinner />
                    {$t('plugins.install.preparing')}
                  {:else if update}
                    <ArrowUpCircle size={12} />
                    {$t('plugins.action.update')}
                  {:else}
                    <Download size={12} />
                    {plugin.installed ? $t('plugins.action.reinstall') : $t('plugins.install.confirm')}
                  {/if}
                </button>
              </svelte:fragment>
            </PluginCard>
          {/each}
        </div>
      {/if}
    </section>
  {/each}
{/if}

<style>
  .group {
    margin-bottom: 18px;
  }

  .group-head {
    display: flex;
    align-items: center;
    gap: 8px;
    margin-bottom: 7px;
    padding-bottom: 5px;
    border-bottom: 1px solid var(--border-color);
  }

  .group-name {
    font-size: 11px;
    font-weight: 700;
    text-transform: uppercase;
    letter-spacing: 0.06em;
    color: var(--text-secondary);
  }

  .group-status {
    font-size: 10px;
    padding: 0 6px;
    border-radius: 3px;
    border: 1px solid transparent;
  }

  .status-trusted {
    color: var(--success);
    border-color: rgba(90, 158, 94, 0.4);
  }

  .status-untrusted,
  .status-unavailable {
    color: var(--warning);
    border-color: rgba(196, 144, 64, 0.45);
  }

  .card-list {
    display: flex;
    flex-direction: column;
    gap: 6px;
  }

  .note {
    margin: 0;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .note.error {
    color: var(--danger);
  }

  .no-match {
    margin: 0;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .empty {
    padding: 26px 20px;
    border: 1px dashed var(--border-color);
    border-radius: 6px;
    text-align: center;
  }

  .empty-title {
    margin: 0 0 5px;
    font-size: 13px;
    font-weight: 600;
    color: var(--text-bright);
  }

  .empty-body {
    margin: 0 0 12px;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .icon-btn {
    display: inline-flex;
    align-items: center;
    padding: 3px;
  }

  .tag-select {
    font-size: 11px;
    max-width: 170px;
  }

  .small {
    display: inline-flex;
    align-items: center;
    gap: 4px;
    font-size: 11px;
    padding: 3px 9px;
    white-space: nowrap;
  }
</style>
