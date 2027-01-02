<script lang="ts">
  // The AI tab writes through its own RPC rather than the dialog's bulk SaveSettings: the backend
  // carries the stored AI section across in a bulk save, because that section decides how much an
  // agent may do without anybody being asked and the bulk save has no way to check a password. The
  // shape of this flow - apply, refusal, inline password, retry or revert - is the plugin-trust
  // re-auth one two tabs down, and it stays deliberately the same shape: the backend decides which
  // write needs the password, and an inline password here is a courtesy, never a second gate.
  import { onMount } from 'svelte';
  import SettingsSection from './SettingsSection.svelte';
  import AIGuardrails from './AIGuardrails.svelte';
  import AIChatModeSection from './AIChatModeSection.svelte';
  import { t } from '../../i18n/messages';
  import type { SettingsSearchViewState } from '../settingsSearch';
  import type { AIDraftFields, SettingsDraft } from './settingsDraft';
  import { aiDraftFields, aiSectionFromDraft, aiWeakensConfirmation } from './settingsDraft';
  import { getSettings } from '../../actions/settingsActions';
  import type { AIPairing } from '../../api/settings';
  import { getPairing, isAIReauthError, rotatePairingToken, saveAISettings, setAIKey } from '../../api/settings';

  export let view: SettingsSearchViewState;
  export let draft: SettingsDraft;

  let busy = false;
  // Set up front when the confirmation select is moved to a looser mode, and again by the backend's
  // refusal if this component's prediction is wrong (a stored mode this file cannot see, for
  // instance). The refusal is the authority; the prediction only puts the field in place early.
  let reauthPrompt = false;
  let reauthFailed = false;
  let masterPassword = '';
  let newKey = '';

  // The section mounts after the dialog's load, so these hold stored values rather than defaults.
  // `lastSaved` is what a refused change is put back to - the controls are bound to the draft, and
  // leaving them showing a policy the vault never took would misreport what is in force.
  let lastSaved: AIDraftFields = aiDraftFields(draft);
  let openedMode = draft.aiConfirmationMode;

  async function save() {
    busy = true;
    try {
      await saveAISettings(aiSectionFromDraft(draft), masterPassword);
      lastSaved = aiDraftFields(draft);
      openedMode = draft.aiConfirmationMode;
      reauthPrompt = false;
      reauthFailed = false;
      masterPassword = '';
      window.dispatchEvent(new CustomEvent('app-settings-updated'));
      // The backend starts or stops the listener inside the same save; re-read the pairing so
      // this block shows what the application actually did with the setting, not what was asked.
      if (draft.aiMcpRootEnabled) void refreshPairing();
      else pairing = null;
    } catch (e) {
      // A refusal after a typed password means that something was wrong; the backend keeps a wrong
      // password and a locked vault identical on purpose, and so does this. Every other failure is
      // reported through the settings error surface by the api wrapper, which rethrows it.
      if (isAIReauthError(e)) {
        reauthFailed = masterPassword !== '';
        reauthPrompt = true;
      }
    } finally {
      busy = false;
    }
  }

  function changeConfirmation() {
    if (aiWeakensConfirmation(openedMode, draft.aiConfirmationMode)) {
      // The looser mode stays un-applied: the password field appears first and the change lands
      // only with it. Cancel puts the stored mode back.
      reauthPrompt = true;
      reauthFailed = false;
      return;
    }
    void save();
  }

  async function confirmReauth() {
    await save();
  }

  function cancelReauth() {
    reauthPrompt = false;
    reauthFailed = false;
    masterPassword = '';
    // Reassigning the prop rather than mutating its fields is what repaints the bound controls.
    draft = { ...draft, ...lastSaved };
  }

  async function applyKey() {
    const key = newKey.trim();
    if (!key) return;
    busy = true;
    try {
      await setAIKey(key);
      newKey = '';
      await refreshKeyState();
    } catch {
      // The wrapper has already reported it; the field keeps the typed key so the user can retry.
    } finally {
      busy = false;
    }
  }

  // Clearing is its own button because this input is always empty: the stored key never travels
  // back over the bridge, so "save with an empty field" could not tell a cleared field from an
  // untouched one and would delete the credential every time anything else was saved.
  async function clearKey() {
    busy = true;
    try {
      await setAIKey('');
      await refreshKeyState();
    } catch {
      // The wrapper has already reported it.
    } finally {
      busy = false;
    }
  }

  async function refreshKeyState() {
    const s = await getSettings();
    if (!s) return;
    draft = { ...draft, aiKeySet: s.aiKeySet ?? false, aiKeyHint: s.aiKeyHint ?? '' };
  }

  // --- local harness pairing ---
  // The pairing state is read from the backend rather than derived from the draft: the endpoint
  // file and token exist exactly while the saved settings say so, and the draft is what the user
  // is still editing. The token is masked by default because this dialog stays open while other
  // eyes are in the room; revealing is a deliberate click.
  let pairing: AIPairing | null = null;
  let tokenShown = false;
  let snippetCopied = false;

  async function refreshPairing() {
    pairing = await getPairing();
    snippetCopied = false;
  }

  onMount(() => {
    if (draft.aiEnabled && draft.aiMcpRootEnabled) void refreshPairing();
  });

  async function rotateToken() {
    busy = true;
    try {
      await rotatePairingToken();
      await refreshPairing();
    } catch {
      // The wrapper has already reported it.
    } finally {
      busy = false;
    }
  }

  async function copySnippet() {
    if (!pairing?.snippet) return;
    try {
      await navigator.clipboard.writeText(pairing.snippet);
      snippetCopied = true;
    } catch {
      // A denied clipboard leaves the <pre> selectable as the fallback path.
      snippetCopied = false;
    }
  }
</script>

<SettingsSection tab="ai" section="general" {view}>
  <div class="section">
    <h4>{$t('settings.ai.general.title')}</h4>
    <label class="checkbox-row">
      <input type="checkbox" bind:checked={draft.aiEnabled} disabled={busy} on:change={() => save()} />
      {$t('settings.ai.enable')}
    </label>
    <p class="setting-hint">{$t('settings.ai.enable.hint')}</p>

    {#if draft.aiEnabled}
      <label class="setting-row">
        <span>{$t('settings.ai.dialect')}</span>
        <select bind:value={draft.aiDialect} disabled={busy} on:change={() => save()}>
          <option value="openai">{$t('settings.ai.dialect.openai')}</option>
          <option value="anthropic">{$t('settings.ai.dialect.anthropic')}</option>
        </select>
      </label>
      <label class="setting-row">
        <span>{$t('settings.ai.baseUrl')}</span>
        <input
          type="text"
          bind:value={draft.aiBaseUrl}
          disabled={busy}
          placeholder={$t('settings.ai.baseUrl.placeholder')}
          on:change={() => save()}
        />
      </label>
      <label class="setting-row">
        <span>{$t('settings.ai.model')}</span>
        <input type="text" bind:value={draft.aiModel} disabled={busy} on:change={() => save()} />
      </label>
      <label class="setting-row">
        <span>{$t('settings.ai.guardModel')}</span>
        <input type="text" bind:value={draft.aiGuardModel} disabled={busy} on:change={() => save()} />
      </label>
      <p class="setting-hint">{$t('settings.ai.guardModel.hint')}</p>

      <!-- The retention window belongs to the AI section and saves through it, like the rest of
           the section; the four values are the closed set the backend clamps to. -->
      <label class="setting-row">
        <span>{$t('settings.ai.retention')}</span>
        <select bind:value={draft.aiHistoryRetentionDays} disabled={busy} on:change={() => save()}>
          <option value={30}>{$t('settings.ai.retention.30')}</option>
          <option value={90}>{$t('settings.ai.retention.90')}</option>
          <option value={180}>{$t('settings.ai.retention.180')}</option>
          <option value={-1}>{$t('settings.ai.retention.never')}</option>
        </select>
      </label>
      <p class="setting-hint">{$t('settings.ai.retention.hint')}</p>

      <div class="key-block">
        <span class="key-label">{$t('settings.ai.key')}</span>
        <p class="setting-hint">
          {#if draft.aiKeySet}
            {$t('settings.ai.key.set', { hint: draft.aiKeyHint })}
          {:else}
            {$t('settings.ai.key.none')}
          {/if}
        </p>
        <div class="key-row">
          <input
            class="key-input"
            type="password"
            bind:value={newKey}
            placeholder={$t('settings.ai.key.placeholder')}
            aria-label={$t('settings.ai.key')}
            disabled={busy}
          />
          <button type="button" class="btn-secondary" disabled={busy || !newKey.trim()} on:click={applyKey}>
            {$t('settings.ai.key.save')}
          </button>
          {#if draft.aiKeySet}
            <button type="button" class="btn-secondary" disabled={busy} on:click={clearKey}>
              {$t('settings.ai.key.clear')}
            </button>
          {/if}
        </div>
      </div>

      <AIChatModeSection />
    {/if}
  </div>
</SettingsSection>

<SettingsSection tab="ai" section="policy" {view}>
  <div class="section">
    <h4>{$t('settings.ai.policy.title')}</h4>
    {#if !draft.aiEnabled}
      <p class="setting-hint">{$t('settings.ai.disabled.hint')}</p>
    {:else}
      {#if reauthPrompt}
        <div class="reauth" role="group" aria-label={$t('settings.ai.reauth.aria')}>
          <p class="reauth-text">{$t('settings.ai.reauth.text')}</p>
          <div class="key-row">
            <!-- svelte-ignore a11y-autofocus -->
            <input
              type="password"
              class="key-input"
              autofocus
              bind:value={masterPassword}
              placeholder={$t('vault.field.master')}
              aria-label={$t('vault.field.master')}
              on:keydown={(e) => e.key === 'Enter' && confirmReauth()}
            />
            <button type="button" class="btn-secondary" disabled={busy || !masterPassword} on:click={confirmReauth}>
              {$t('common.confirm')}
            </button>
            <button type="button" class="btn-secondary" disabled={busy} on:click={cancelReauth}>
              {$t('common.cancel')}
            </button>
          </div>
          {#if reauthFailed}
            <p class="reauth-error">{$t('settings.ai.reauth.failed')}</p>
          {/if}
        </div>
      {/if}

      <label class="setting-row">
        <span>{$t('settings.ai.confirmation')}</span>
        <select bind:value={draft.aiConfirmationMode} disabled={busy} on:change={changeConfirmation}>
          <option value="strict">{$t('settings.ai.confirmation.strict')}</option>
          <option value="guard">{$t('settings.ai.confirmation.guard')}</option>
          <option value="bypass">{$t('settings.ai.confirmation.bypass')}</option>
        </select>
      </label>
      <p class="setting-hint">{$t('settings.ai.confirmation.hint')}</p>

      <label class="setting-row">
        <span>{$t('settings.ai.scope')}</span>
        <select bind:value={draft.aiChatScope} disabled={busy} on:change={() => save()}>
          <option value="currentSession">{$t('settings.ai.scope.current')}</option>
          <option value="allOpenSessions">{$t('settings.ai.scope.all')}</option>
        </select>
      </label>

      <label class="checkbox-row">
        <input type="checkbox" bind:checked={draft.aiAllowNewConnections} disabled={busy} on:change={() => save()} />
        {$t('settings.ai.allowNewConnections')}
      </label>

      <!-- Prompt and stop-list live in the policy section because they are policy: a guardrail edit
           can cost the master password, and the re-auth block above is where that conversation
           happens. AIGuardrails only mutates the draft and calls save back here. -->
      <AIGuardrails {draft} {busy} apply={() => save()} />
    {/if}
  </div>
</SettingsSection>

<SettingsSection tab="ai" section="pairing" {view}>
  <div class="section">
    <h4>{$t('settings.ai.pairing.title')}</h4>
    {#if !draft.aiEnabled}
      <p class="setting-hint">{$t('settings.ai.disabled.hint')}</p>
    {:else}
      <label class="checkbox-row">
        <input type="checkbox" bind:checked={draft.aiMcpRootEnabled} disabled={busy} on:change={() => save()} />
        {$t('settings.ai.pairing.enable')}
      </label>
      <p class="setting-hint">{$t('settings.ai.pairing.note')}</p>

      {#if draft.aiMcpRootEnabled}
        {#if pairing?.token}
          <div class="pairing">
            <div class="pairing-row">
              <span class="key-label">{$t('settings.ai.pairing.token')}</span>
              <code class="mono">{tokenShown ? pairing.token : '••••••••••••••••'}</code>
            </div>
            <div class="key-row">
              <button type="button" class="btn-secondary" disabled={busy} on:click={() => (tokenShown = !tokenShown)}>
                {$t(tokenShown ? 'settings.ai.pairing.token.hide' : 'settings.ai.pairing.token.show')}
              </button>
              <button type="button" class="btn-secondary" disabled={busy} on:click={rotateToken}>
                {$t('settings.ai.pairing.rotate')}
              </button>
            </div>
            <p class="setting-hint">{$t('settings.ai.pairing.rotate.hint')}</p>
            <div class="pairing-row">
              <span class="key-label">{$t('settings.ai.pairing.endpointFile')}</span>
              <code class="mono path">{pairing.endpointFile}</code>
            </div>
            <span class="key-label">{$t('settings.ai.pairing.snippet')}</span>
            <pre class="snippet">{pairing.snippet}</pre>
            <div class="key-row">
              <button type="button" class="btn-secondary" disabled={busy} on:click={copySnippet}>
                {$t('settings.ai.pairing.snippet.copy')}
              </button>
              {#if snippetCopied}<span class="copied">{$t('settings.ai.pairing.snippet.copied')}</span>{/if}
            </div>
          </div>
        {:else}
          <p class="setting-hint">{$t('settings.ai.pairing.waiting')}</p>
        {/if}
      {/if}
    {/if}
  </div>
</SettingsSection>

<style>
  /* .section, .checkbox-row and .setting-row come from settingsShared.css, as in every other
     settings section; these are only the parts of this tab that have no shared equivalent. */
  .reauth { border: 1px solid var(--accent); border-radius: 6px; padding: 10px; display: flex; flex-direction: column; gap: 8px; }
  .reauth-text { margin: 0; font-size: 12px; line-height: 1.4; }
  .reauth-error { margin: 0; font-size: 11px; color: var(--error-color, #e06c75); }
  .key-block { display: flex; flex-direction: column; gap: 6px; }
  .key-label { font-size: 12px; color: var(--text-secondary); }
  .key-row { display: flex; gap: 8px; flex-wrap: wrap; }
  .key-input { flex: 1; min-width: 200px; padding: 6px 8px; border-radius: 6px; border: 1px solid var(--border-color); background: transparent; color: inherit; }
  .btn-secondary { padding: 6px 10px; border-radius: 6px; border: 1px solid var(--border-color); background: transparent; color: inherit; cursor: pointer; font-size: 12px; }
  .btn-secondary:disabled { opacity: 0.5; cursor: default; }
  .pairing { display: flex; flex-direction: column; gap: 6px; border: 1px solid var(--border-color); border-radius: 6px; padding: 10px; }
  .pairing-row { display: flex; align-items: center; gap: 8px; flex-wrap: wrap; }
  .mono { font-family: monospace; font-size: 11px; user-select: all; }
  .path { word-break: break-all; }
  .snippet { margin: 0; padding: 8px; border-radius: 6px; border: 1px solid var(--border-color); font-family: monospace; font-size: 11px; white-space: pre-wrap; word-break: break-all; user-select: all; }
  .copied { font-size: 11px; color: var(--text-secondary); align-self: center; }
</style>
