import assert from 'node:assert/strict';
import { aiSectionFromDraft, aiWeakensConfirmation, defaultSettingsDraft, draftFromSettings, draftToSettings } from './settingsDraft';
import { DEFAULT_ALWAYS_CONFIRM_COMMANDS } from '../ai/stoplist';
import { findHotkeyConflict } from './hotkeyConflicts';
import type { AppSettings } from '../../api/settings';

function settings(overrides: Partial<AppSettings>): AppSettings {
  return { ...(draftToSettings(defaultSettingsDraft()) as AppSettings), ...overrides };
}

// A locked vault reads as null, and a half-filled form there would invite the user to save the
// blanks over settings they never saw.
{
  assert.deepEqual(
    draftFromSettings(null),
    defaultSettingsDraft(),
    'a null read must produce the defaults, not a partially populated draft',
  );
}

// `??` and `||` are not interchangeable here: a real 0 or false has to survive, while an empty
// string means "unset" for a text field.
{
  const d = draftFromSettings(settings({
    transferSpeedLimitKbps: 0,
    pingEnabled: false,
    updateCheckOnStartup: false,
    auditRetentionDays: 0,
  }));
  assert.equal(d.transferSpeedLimitKbps, 0, 'a speed limit of 0 means unlimited and must not fall back');
  assert.equal(d.pingEnabled, false, 'ping disabled must not fall back to the default true');
  assert.equal(d.updateCheckOnStartup, false, 'update check disabled must not fall back to true');
  assert.equal(d.auditRetentionDays, 0, 'a retention of 0 days must survive as the value it is');
}

// Reconnect ships on, so a backend that omits the fields (an older build) must read as on, while a
// deliberate opt-out must stay off.
{
  const partial = { ...settings({}) } as Partial<AppSettings>;
  delete partial.autoReconnect;
  delete partial.preserveTerminalContext;
  const omitted = draftFromSettings(partial as AppSettings);
  assert.equal(omitted.autoReconnect, true, 'auto-reconnect missing from the payload must default to on');
  assert.equal(omitted.preserveTerminalContext, true, 'context preservation missing from the payload must default to on');

  const off = draftFromSettings(settings({ autoReconnect: false, preserveTerminalContext: false }));
  assert.equal(off.autoReconnect, false, 'auto-reconnect disabled must not fall back to true');
  assert.equal(off.preserveTerminalContext, false, 'context preservation disabled must not fall back to true');
}

// The AI section ships off: a vault written before the feature has none of these fields, and the
// draft must fall back to the domain's defaults (feature off, strictest confirmation, narrowest
// scope, OpenAI-compatible dialect) rather than blanks, which the broker would read as "unset" and
// normalize differently in a save.
{
  const d = defaultSettingsDraft();
  assert.equal(d.aiEnabled, false, 'the AI master switch ships off');
  assert.equal(d.aiConfirmationMode, 'strict', 'the confirmation default must be the mode that asks the most');
  assert.equal(d.aiChatScope, 'currentSession', 'the chat scope default must be the one that reaches the least');
  assert.equal(d.aiDialect, 'openai', 'the dialect default must be the OpenAI-compatible one');
  assert.equal(d.aiBaseUrl, '', 'no endpoint is named until the user names one');
  assert.equal(d.aiModel, '', 'no model is named until the user names one');
  assert.equal(d.aiKeySet, false, 'a fresh draft claims no stored key');
  assert.equal(d.aiKeyHint, '', 'a fresh draft has no key hint');

  // Round-trip: what the backend sent has to come back out of the save payload unchanged, or a
  // save from another tab would silently rewrite the AI section the dialog never showed.
  const configured = draftFromSettings(settings({
    aiEnabled: true,
    aiDialect: 'anthropic',
    aiConfirmationMode: 'bypass',
    aiChatScope: 'allOpenSessions',
    aiAllowNewConnections: true,
    aiMcpRootEnabled: true,
    aiBaseUrl: 'https://gw.example/v1',
    aiModel: 'some-model',
    aiGuardModel: 'some-guard',
    aiHistoryRetentionDays: 90,
    aiKeySet: true,
    aiKeyHint: '…9f2c',
  }));
  const savedAI = draftToSettings(configured);
  assert.equal(savedAI.aiEnabled, true, 'aiEnabled must survive the save payload');
  assert.equal(savedAI.aiDialect, 'anthropic', 'aiDialect must survive the save payload');
  assert.equal(savedAI.aiBaseUrl, 'https://gw.example/v1', 'aiBaseUrl must survive the save payload');
  assert.equal(savedAI.aiKeyHint, '…9f2c', 'the key hint must survive; it is how the dialog names the stored key');
  assert.equal(savedAI.aiModel, 'some-model', 'aiModel must survive the save payload');
  assert.equal(savedAI.aiHistoryRetentionDays, 90, 'the retention window must survive the save payload');

  // `??` vs `||` again, on the fields where empty or false is a real value: an empty base URL means
  // "the provider's public endpoint", and AI-off must not fall back to the on state of another read.
  const offAndEmpty = draftFromSettings(settings({
    aiEnabled: false,
    aiBaseUrl: '',
    aiModel: '',
    aiKeySet: false,
  }));
  assert.equal(offAndEmpty.aiEnabled, false, 'AI disabled must not fall back to enabled');
  assert.equal(offAndEmpty.aiBaseUrl, '', 'an empty base URL means the provider default and must stay empty');
  assert.equal(offAndEmpty.aiKeySet, false, 'a cleared key must read as no key');

  // The guardrails ride the same draft. The stop-list case that matters is the explicit empty
  // one: `??` not `||`, or clearing "always confirm" would silently repopulate the defaults the
  // user just deleted, which is a security setting being restored behind their back.
  const guardrails = draftFromSettings(settings({
    aiSystemPrompt: 'answer in Russian',
    aiAlwaysConfirmCommands: [],
  }));
  assert.equal(guardrails.aiSystemPrompt, 'answer in Russian', 'the prompt addition must survive the load');
  assert.deepEqual(guardrails.aiAlwaysConfirmCommands, [], 'an explicitly empty stop-list must stay empty');
  const guardSection = aiSectionFromDraft(guardrails);
  assert.equal(guardSection.systemPrompt, 'answer in Russian', 'the prompt addition must reach the AI save payload');
  assert.deepEqual(guardSection.alwaysConfirmCommands, [], 'the emptied stop-list must reach the AI save payload');

  // A fresh draft mirrors the backend's normalization of an absent field: the dialog shows the
  // starter set that the broker will actually enforce, not a blank that hides it.
  assert.deepEqual(
    defaultSettingsDraft().aiAlwaysConfirmCommands,
    DEFAULT_ALWAYS_CONFIRM_COMMANDS as string[],
    'a vault that never set the stop-list must show the defaults, not nothing'
  );
}

// The AI save only asks for the master password when the confirmation policy gets looser, so the
// draft has to be able to answer that question the same way the domain does: an unset stored mode
// counts as needing the password, and an unrecognised mode ranks as the strictest.
{
  assert.equal(aiWeakensConfirmation('strict', 'strict'), false, 'keeping the mode needs no re-auth');
  assert.equal(aiWeakensConfirmation('strict', 'guard'), true, 'strict to guard asks less, so it must cost the password');
  assert.equal(aiWeakensConfirmation('strict', 'bypass'), true, 'strict to bypass must cost the password');
  assert.equal(aiWeakensConfirmation('guard', 'strict'), false, 'tightening the policy stays a one-click change');
  assert.equal(aiWeakensConfirmation('bypass', 'guard'), false, 'tightening from the loosest mode stays free');
  assert.equal(aiWeakensConfirmation('', 'strict'), true, 'naming a mode over an unset stored one must ask');
  assert.equal(aiWeakensConfirmation('strict', ''), false, 'an empty incoming mode is not a loosening; Normalized resolves it');
  assert.equal(aiWeakensConfirmation('mystery', 'strict'), false, 'a garbled stored mode ranks as the strictest, so naming strict is not a loosening');
  assert.equal(aiWeakensConfirmation('mystery', 'guard'), true, 'a move away from a garbled stored mode reads as a downgrade and must ask');
  assert.equal(aiWeakensConfirmation('mystery', 'bypass'), true, 'moving to bypass from an unrecognised mode must cost the password');
}

// A vault written before the AI feature has none of the ai* fields: every one of them must fall
// back to the domain's default rather than to undefined, because the AI tab renders from the draft.
{
  const preAI = settings({}) as Partial<AppSettings>;
  for (const key of [
    'aiEnabled', 'aiDialect', 'aiConfirmationMode', 'aiChatScope', 'aiAllowNewConnections',
    'aiMcpRootEnabled', 'aiBaseUrl', 'aiModel', 'aiGuardModel', 'aiKeySet', 'aiKeyHint',
  ]) {
    delete preAI[key as keyof AppSettings];
  }
  const d = draftFromSettings(preAI as AppSettings);
  assert.equal(d.aiEnabled, false, 'a pre-AI vault reads as AI off, not undefined');
  assert.equal(d.aiDialect, 'openai', 'the dialect default matches domain.DefaultAISettings');
  assert.equal(d.aiConfirmationMode, 'strict', 'the confirmation default is the strictest mode');
  assert.equal(d.aiChatScope, 'currentSession', 'the chat scope default is the narrowest one');
  assert.equal(d.aiAllowNewConnections, false, 'opening new connections is off until asked');
  assert.equal(d.aiMcpRootEnabled, false, 'the local harness root is off until asked');
  assert.equal(d.aiBaseUrl, '', 'no endpoint is named on a fresh vault');
  assert.equal(d.aiKeySet, false, 'no key is claimed on a fresh vault');
}

// AI values the backend did send must survive a read and a save unchanged: the bulk save carries
// them back over the bridge, and a value dropped on the way would silently rewrite the section.
{
  const d = draftFromSettings(settings({
    aiEnabled: true,
    aiDialect: 'anthropic',
    aiConfirmationMode: 'bypass',
    aiChatScope: 'allOpenSessions',
    aiAllowNewConnections: true,
    aiMcpRootEnabled: true,
    aiBaseUrl: 'https://gateway.example/v1',
    aiModel: 'claude-x',
    aiGuardModel: 'claude-y',
    aiKeySet: true,
    aiKeyHint: '…9f2c',
  }));
  const saved = draftToSettings(d);
  assert.equal(saved.aiEnabled, true, 'aiEnabled must survive the save payload');
  assert.equal(saved.aiDialect, 'anthropic', 'aiDialect must survive the save payload');
  assert.equal(saved.aiBaseUrl, 'https://gateway.example/v1', 'aiBaseUrl must survive the save payload');
  assert.equal(saved.aiKeyHint, '…9f2c', 'the key hint must survive - it is how the dialog names the stored key');
  assert.equal(saved.aiGuardModel, 'claude-y', 'aiGuardModel must survive the save payload');
}

// The AI save only asks for the master password when the policy gets looser. The frontend mirrors
// the domain rule so the password field appears before the refusal, and the mirror has to agree
// with the original on exactly the cases where the original asks.
{
  assert.equal(aiWeakensConfirmation('strict', 'strict'), false, 'keeping the mode needs no re-auth');
  assert.equal(aiWeakensConfirmation('strict', 'guard'), true, 'strict to guard asks less and must cost the password');
  assert.equal(aiWeakensConfirmation('strict', 'bypass'), true, 'strict to bypass must cost the password');
  assert.equal(aiWeakensConfirmation('bypass', 'strict'), false, 'tightening the policy stays a one-click change');
  assert.equal(aiWeakensConfirmation('bypass', ''), false, 'an empty incoming mode is not a loosening');
  assert.equal(aiWeakensConfirmation('', 'strict'), true, 'naming a mode over an unset stored one must ask');
  assert.equal(aiWeakensConfirmation('strict', ''), false, 'an incoming empty mode resolves to strict, which is not looser');
  assert.equal(aiWeakensConfirmation('mystery', 'strict'), false, 'an unrecognised stored mode ranks as the strictest');
  assert.equal(aiWeakensConfirmation('mystery', 'bypass'), true, 'a move away from a garbled stored mode reads as a downgrade');
}

{
  const d = draftFromSettings(settings({ terminalFontFamily: '', theme: '', language: '' }));
  const defaults = defaultSettingsDraft();
  assert.equal(d.terminalFontFamily, defaults.terminalFontFamily, 'an empty font stack falls back');
  assert.equal(d.theme, defaults.theme, 'an empty theme falls back');
  assert.equal(d.language, defaults.language, 'an empty language falls back to English');
}

// The stored form has to be the one the dispatcher compares against, whatever the field last held.
{
  const d = defaultSettingsDraft();
  d.sessionHotkeyCreate = 'CTRL+SHIFT+t';
  const saved = draftToSettings(d);
  assert.equal(
    saved.sessionHotkeyCreate,
    draftFromSettings(settings({ sessionHotkeyCreate: 'ctrl+shift+T' })).sessionHotkeyCreate,
    'the same binding typed in different cases must save identically',
  );
}

{
  // The message is assembled from the pack, so the test supplies the lookup rather than a copy of
  // the English wording - a reworded translation must not fail this.
  const label = (key: string, vars?: Record<string, string | number>) =>
    vars ? `${vars.first}|${vars.second}` : key;

  const d = defaultSettingsDraft();
  assert.equal(findHotkeyConflict(d, label), '', 'the shipped defaults must not conflict with each other');

  d.sessionHotkeyNext = d.sessionHotkeyCreate;
  assert.equal(
    findHotkeyConflict(d, label),
    'settings.hotkeys.action.create|settings.hotkeys.action.next',
    'two actions on one binding must be reported by both names, in binding order',
  );
}

// An unbound action is not a conflict, however many of them there are.
{
  const d = defaultSettingsDraft();
  d.sessionHotkeyNext = '';
  d.sessionHotkeyPrev = '';
  assert.equal(
    findHotkeyConflict(d, (key) => key),
    '',
    'empty fields mean "no shortcut", not "the same shortcut"',
  );
}

console.log('settingsDraft.test passed');
