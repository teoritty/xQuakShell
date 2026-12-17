<!-- Saved AI conversations, newest first, rendered in the panel's own body: the History button
     toggles between this and the transcript, so the conversation being browsed never leaves the
     window it belongs to. Presentational: the list is fetched by the panel and the restore
     sequencing lives in actions; this only decides how a row looks and when it asks. -->
<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import { currentLocale, t } from '../../i18n/messages';
  import { isSameCalendarDay } from './chatDates';
  import type { AIChatSummary } from '../../actions/aiActions';

  export let chats: AIChatSummary[] = [];
  export let error = '';
  /** One restore at a time: the backend replaces a transcript whole, and a second click during a round trip would race the first. */
  export let busy = false;

  const dispatch = createEventDispatcher<{ restore: string }>();

  // Formatting is the browser's, in whatever language the app is showing; the only judgement made
  // here is today-versus-earlier, and that one is a tested comparison, not an Intl guess.
  function whenOf(iso: string): string {
    const date = new Date(iso);
    const time = date.toLocaleTimeString($currentLocale, { hour: '2-digit', minute: '2-digit' });
    if (isSameCalendarDay(iso, new Date())) return `${$t('ai.panel.history.today')} ${time}`;
    return date.toLocaleDateString($currentLocale, { day: 'numeric', month: 'long', year: 'numeric' });
  }
</script>

<div class="history" role="region" aria-label={$t('ai.panel.history')}>
  {#if error}
    <p class="error">{error}</p>
  {/if}
  {#if chats.length === 0 && !error}
    <p class="empty">{$t('ai.panel.history.empty')}</p>
  {/if}
  <ul class="chats">
    {#each chats as row (row.chatId)}
      <li class="chat">
        <div class="meta">
          <span class="when">{whenOf(row.updatedAt)}</span>
          {#if row.connectionName}
            <span class="conn">{row.connectionName}</span>
          {/if}
          <span class="count">{$t('ai.panel.history.messages', { count: row.messageCount })}</span>
          <button class="restore" type="button" disabled={busy} on:click={() => dispatch('restore', row.chatId)}>
            {$t('ai.panel.history.restore')}
          </button>
        </div>
        <p class="preview">{row.preview}</p>
      </li>
    {/each}
  </ul>
</div>

<style>
  .history {
    display: flex;
    flex-direction: column;
    gap: 6px;
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 8px 10px;
  }
  .chats {
    list-style: none;
    margin: 0;
    padding: 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .chat {
    display: flex;
    flex-direction: column;
    gap: 4px;
    padding: 6px 8px;
    border: 1px solid var(--border-color);
    border-radius: 6px;
    background: var(--bg-secondary);
  }
  .meta {
    display: flex;
    align-items: center;
    gap: 8px;
    font-size: 11px;
    color: var(--text-secondary);
  }
  .when {
    color: var(--text-bright);
  }
  .conn {
    flex: 1;
  }
  .preview {
    margin: 0;
    font-size: 12px;
    color: var(--text-secondary);
    white-space: nowrap;
    overflow: hidden;
    text-overflow: ellipsis;
  }
  .restore {
    padding: 2px 8px;
    border: 1px solid var(--border-color);
    border-radius: 4px;
    background: var(--bg-input);
    color: var(--text-bright);
    font-size: 12px;
    cursor: pointer;
  }
  .restore:hover:not(:disabled) {
    color: var(--accent);
    border-color: var(--accent);
  }
  .restore:disabled {
    opacity: 0.6;
    cursor: default;
  }
  .empty {
    margin: 0;
    font-size: 12px;
    color: var(--text-secondary);
  }
  .error {
    margin: 0;
    font-size: 12px;
    color: var(--danger);
  }
</style>
