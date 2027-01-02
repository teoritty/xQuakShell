<script lang="ts">
  // Whether the window carries one chat that follows the active session or each session keeps
  // its own. The lock is not decoration: mode-aware readers resolve the chat binding by mode, so
  // flipping it while a chat is on screen could leave the panel rendering a chat nobody opened.
  // canEditAIChatMode reads the same two stores the layout writes, so there is one truth about
  // an open chat here and in the attachment planner.
  import { t } from '../../i18n/messages';
  import { aiChatMode, saveAIChatMode } from '../../stores/aiChatMode';
  import { aiPanelOpenFor, canEditAIChatMode } from '../../stores/aiPanelState';
  import { aiHomeOpen } from '../../stores/aiHomeState';

  $: canEdit = canEditAIChatMode($aiHomeOpen, $aiPanelOpenFor);
</script>

<div class="chat-mode">
  <span class="mode-label">{$t('settings.ai.chatMode.title')}</span>
  <label class="checkbox-row">
    <input
      type="radio"
      name="ai-chat-mode"
      checked={$aiChatMode === 'follow'}
      disabled={!canEdit}
      onchange={() => saveAIChatMode('follow')}
    />
    {$t('settings.ai.chatMode.follow')}
  </label>
  <label class="checkbox-row">
    <input
      type="radio"
      name="ai-chat-mode"
      checked={$aiChatMode === 'per-session'}
      disabled={!canEdit}
      onchange={() => saveAIChatMode('per-session')}
    />
    {$t('settings.ai.chatMode.perSession')}
  </label>
  {#if !canEdit}
    <p class="mode-locked">{$t('settings.ai.chatMode.locked')}</p>
  {/if}
</div>

<style>
  .chat-mode { display: flex; flex-direction: column; gap: 6px; }
  .mode-label { font-size: 12px; color: var(--text-secondary); }
  .mode-locked { margin: 0; font-size: 11px; line-height: 1.4; color: var(--text-secondary); }
</style>
