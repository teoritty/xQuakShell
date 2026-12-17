import {
  DEFAULT_LOCAL_TERMINAL_HOTKEY,
  DEFAULT_SESSION_HOTKEYS,
  DEFAULT_TERMINAL_TOOL_HOTKEYS,
  type AISettingsSection,
  type AppSettings,
} from '../../api/settings';
import { normalizeHotkey } from '../../hotkeys/hotkeys';
import { DEFAULT_ALWAYS_CONFIRM_COMMANDS } from '../ai/stoplist';
import { DEFAULT_UI_SCALE_PERCENT } from '../uiScale';
import { normalizeTabCloseButtonMode, type TabCloseButtonMode } from '../../stores/tabCloseButton';

/**
 * The settings the dialog edits, as one record.
 *
 * It exists so the defaults live in one testable place. They used to be thirty `?? 5` fallbacks
 * spread through the dialog's load function, where the value a field falls back to was visible only
 * to whoever was reading that line, and adding a setting meant remembering to touch three places in
 * the same component.
 *
 * Session state the dialog shows but does not save - whether secret logging is on for this run, the
 * interface scale the dialog opened with - is deliberately not here. This is the payload, and
 * nothing else.
 */
export interface SettingsDraft {
  lockoutEnabled: boolean;
  lockoutIdleMinutes: number;
  lockOnMinimize: boolean;
  terminalFontFamily: string;
  terminalFontSize: number;
  terminalFontColor: string;
  externalEditorPath: string;
  theme: string;
  language: string;
  uiScalePercent: number;
  tabCloseButton: TabCloseButtonMode;
  pingEnabled: boolean;
  pingMode: string;
  pingIntervalSeconds: number;
  maxConcurrentPings: number;
  transferSpeedLimitKbps: number;
  connectionTimeoutSeconds: number;
  maxConcurrentTransfers: number;
  defaultUploadExistsAction: string;
  defaultDownloadExistsAction: string;
  sessionHotkeyCreate: string;
  sessionHotkeyNext: string;
  sessionHotkeyPrev: string;
  sessionHotkeyClose: string;
  localTerminalShellId: string;
  localTerminalHotkey: string;
  terminalSearchHotkey: string;
  multiInputHotkey: string;
  multiInputStopHotkey: string;
  auditLogEnabled: boolean;
  auditRetentionMode: string;
  auditRetentionDays: number;
  auditRetentionCount: number;
  auditShowUsername: boolean;
  auditShowConnection: boolean;
  debugLogWindowEnabled: boolean;
  debugLogLevel: string;
  updateCheckOnStartup: boolean;
  autoReconnect: boolean;
  preserveTerminalContext: boolean;
  // The AI fields ride along in the bulk save payload but change nothing: the backend's SaveSettings
  // carries the stored AI section across rather than taking the dialog's, because that section is
  // written only through a dedicated RPC that can check a master password. The endpoint key has no
  // field here in either direction - only whether one is set, and a tail to tell two apart.
  aiEnabled: boolean;
  aiDialect: string;
  aiConfirmationMode: string;
  aiChatScope: string;
  aiAllowNewConnections: boolean;
  aiMcpRootEnabled: boolean;
  aiBaseUrl: string;
  aiModel: string;
  aiGuardModel: string;
  aiHistoryRetentionDays: number;
  aiSystemPrompt: string;
  aiAlwaysConfirmCommands: string[];
  aiKeySet: boolean;
  aiKeyHint: string;
}

export const DEFAULT_TERMINAL_FONT = 'Cascadia Code, Consolas, Courier New, monospace';

/** The values shown before anything is loaded, and the fallback for every field the backend omits. */
export function defaultSettingsDraft(): SettingsDraft {
  return {
    lockoutEnabled: false,
    lockoutIdleMinutes: 5,
    lockOnMinimize: false,
    terminalFontFamily: DEFAULT_TERMINAL_FONT,
    terminalFontSize: 14,
    terminalFontColor: '#cccccc',
    externalEditorPath: '',
    theme: 'dark',
    language: 'en',
    uiScalePercent: DEFAULT_UI_SCALE_PERCENT,
    tabCloseButton: 'hover',
    pingEnabled: true,
    pingMode: 'interval',
    pingIntervalSeconds: 5,
    maxConcurrentPings: 16,
    transferSpeedLimitKbps: 0,
    connectionTimeoutSeconds: 15,
    maxConcurrentTransfers: 4,
    defaultUploadExistsAction: 'ask',
    defaultDownloadExistsAction: 'ask',
    sessionHotkeyCreate: DEFAULT_SESSION_HOTKEYS.create,
    sessionHotkeyNext: DEFAULT_SESSION_HOTKEYS.next,
    sessionHotkeyPrev: DEFAULT_SESSION_HOTKEYS.prev,
    sessionHotkeyClose: DEFAULT_SESSION_HOTKEYS.close,
    localTerminalShellId: '',
    localTerminalHotkey: DEFAULT_LOCAL_TERMINAL_HOTKEY,
    terminalSearchHotkey: DEFAULT_TERMINAL_TOOL_HOTKEYS.search,
    multiInputHotkey: DEFAULT_TERMINAL_TOOL_HOTKEYS.multiInput,
    multiInputStopHotkey: DEFAULT_TERMINAL_TOOL_HOTKEYS.multiInputStop,
    auditLogEnabled: false,
    auditRetentionMode: 'days',
    auditRetentionDays: 30,
    auditRetentionCount: 100,
    auditShowUsername: false,
    auditShowConnection: false,
    debugLogWindowEnabled: false,
    // Mirrors loghub.DefaultLevel. The backend stores this field with `omitempty`, so an install
    // that never touched Developer settings sends nothing and the host resolves its own default;
    // if the two disagree the dialog reports a level the process is not running at.
    debugLogLevel: 'warn',
    updateCheckOnStartup: true,
    autoReconnect: true,
    preserveTerminalContext: true,
    // Mirrors domain.DefaultAISettings: a vault that never mentioned AI is off, asks the most,
    // reaches the least, and names no endpoint. Naming a gate here would send prompts somewhere the
    // user never chose, which is what the domain comment on that function is guarding.
    aiEnabled: false,
    aiDialect: 'openai',
    aiConfirmationMode: 'strict',
    aiChatScope: 'currentSession',
    aiAllowNewConnections: false,
    aiMcpRootEnabled: false,
    aiBaseUrl: '',
    aiModel: '',
    aiGuardModel: '',
    // Mirrors domain.AIHistoryDefaultDays; a vault that predates the field reads back 0 and the
    // backend normalizes that to the same month, so the dialog and the store agree either way.
    aiHistoryRetentionDays: 30,
    // An empty addition means "built-in prompt only"; the built-in never lives in the draft.
    aiSystemPrompt: '',
    // Mirrors domain.DefaultAlwaysConfirmCommands: the backend normalizes an absent list to the
    // same starter set, so the dialog shows what the broker will actually enforce.
    aiAlwaysConfirmCommands: [...DEFAULT_ALWAYS_CONFIRM_COMMANDS],
    aiKeySet: false,
    aiKeyHint: '',
  };
}

/**
 * Builds the editable draft from what the backend returned.
 *
 * A null settings object means the vault is locked or the read failed, and the answer there is the
 * defaults rather than a half-filled form: showing a blank font size next to a filled timeout would
 * invite the user to save the blank one.
 *
 * Numbers and booleans fall back on `??` so a legitimate 0 or false survives; strings fall back on
 * `||` so an empty string is treated as unset, which is what an empty text field means here.
 */
export function draftFromSettings(s: AppSettings | null): SettingsDraft {
  const d = defaultSettingsDraft();
  if (!s) return d;
  return {
    lockoutEnabled: s.lockoutEnabled ?? d.lockoutEnabled,
    lockoutIdleMinutes: s.lockoutIdleMinutes ?? d.lockoutIdleMinutes,
    lockOnMinimize: s.lockOnMinimize ?? d.lockOnMinimize,
    terminalFontFamily: s.terminalFontFamily || d.terminalFontFamily,
    terminalFontSize: s.terminalFontSize || d.terminalFontSize,
    terminalFontColor: s.terminalFontColor || d.terminalFontColor,
    externalEditorPath: s.externalEditorPath || d.externalEditorPath,
    theme: s.theme || d.theme,
    language: s.language || d.language,
    uiScalePercent: s.uiScalePercent ?? d.uiScalePercent,
    tabCloseButton: normalizeTabCloseButtonMode(s.tabCloseButton),
    pingEnabled: s.pingEnabled ?? d.pingEnabled,
    pingMode: s.pingMode ?? d.pingMode,
    pingIntervalSeconds: s.pingIntervalSeconds ?? d.pingIntervalSeconds,
    maxConcurrentPings: s.maxConcurrentPings ?? d.maxConcurrentPings,
    transferSpeedLimitKbps: s.transferSpeedLimitKbps ?? d.transferSpeedLimitKbps,
    connectionTimeoutSeconds: s.connectionTimeoutSeconds ?? d.connectionTimeoutSeconds,
    maxConcurrentTransfers: s.maxConcurrentTransfers ?? d.maxConcurrentTransfers,
    defaultUploadExistsAction: s.defaultUploadExistsAction || d.defaultUploadExistsAction,
    defaultDownloadExistsAction: s.defaultDownloadExistsAction || d.defaultDownloadExistsAction,
    sessionHotkeyCreate: normalizeHotkey(s.sessionHotkeyCreate || d.sessionHotkeyCreate),
    sessionHotkeyNext: normalizeHotkey(s.sessionHotkeyNext || d.sessionHotkeyNext),
    sessionHotkeyPrev: normalizeHotkey(s.sessionHotkeyPrev || d.sessionHotkeyPrev),
    sessionHotkeyClose: normalizeHotkey(s.sessionHotkeyClose || d.sessionHotkeyClose),
    // An empty shell id is meaningful - it means this platform's default - so it is carried
    // through rather than filled in from the default draft.
    localTerminalShellId: s.localTerminalShellId ?? d.localTerminalShellId,
    localTerminalHotkey: normalizeHotkey(s.localTerminalHotkey || d.localTerminalHotkey),
    terminalSearchHotkey: normalizeHotkey(s.terminalSearchHotkey || d.terminalSearchHotkey),
    multiInputHotkey: normalizeHotkey(s.multiInputHotkey || d.multiInputHotkey),
    multiInputStopHotkey: normalizeHotkey(s.multiInputStopHotkey || d.multiInputStopHotkey),
    auditLogEnabled: s.auditLogEnabled ?? d.auditLogEnabled,
    auditRetentionMode: s.auditRetentionMode ?? d.auditRetentionMode,
    auditRetentionDays: s.auditRetentionDays ?? d.auditRetentionDays,
    auditRetentionCount: s.auditRetentionCount ?? d.auditRetentionCount,
    auditShowUsername: s.auditShowUsername ?? d.auditShowUsername,
    auditShowConnection: s.auditShowConnection ?? d.auditShowConnection,
    debugLogWindowEnabled: s.debugLogWindowEnabled ?? d.debugLogWindowEnabled,
    debugLogLevel: s.debugLogLevel || d.debugLogLevel,
    updateCheckOnStartup: s.updateCheckOnStartup ?? d.updateCheckOnStartup,
    autoReconnect: s.autoReconnect ?? d.autoReconnect,
    preserveTerminalContext: s.preserveTerminalContext ?? d.preserveTerminalContext,
    // A vault written before the AI feature omits all of these (`omitempty` on the wire), so every
    // one has to resolve to the domain default rather than to undefined. The enum-ish strings fall
    // back on `||` the way theme and language do; the free-text endpoint fields fall back on `??`,
    // because there an empty string is the value - "no endpoint named yet" - not a missing one.
    aiEnabled: s.aiEnabled ?? d.aiEnabled,
    aiDialect: s.aiDialect || d.aiDialect,
    aiConfirmationMode: s.aiConfirmationMode || d.aiConfirmationMode,
    aiChatScope: s.aiChatScope || d.aiChatScope,
    aiAllowNewConnections: s.aiAllowNewConnections ?? d.aiAllowNewConnections,
    aiMcpRootEnabled: s.aiMcpRootEnabled ?? d.aiMcpRootEnabled,
    aiBaseUrl: s.aiBaseUrl ?? d.aiBaseUrl,
    aiModel: s.aiModel ?? d.aiModel,
    aiGuardModel: s.aiGuardModel ?? d.aiGuardModel,
    aiHistoryRetentionDays: s.aiHistoryRetentionDays ?? d.aiHistoryRetentionDays,
    aiSystemPrompt: s.aiSystemPrompt ?? d.aiSystemPrompt,
    // ?? and not ||: the backend round-trips an explicitly empty stop-list ("pin nothing"), and
    // falling back to the defaults there would repopulate entries the user deliberately deleted.
    aiAlwaysConfirmCommands: s.aiAlwaysConfirmCommands ?? d.aiAlwaysConfirmCommands,
    aiKeySet: s.aiKeySet ?? d.aiKeySet,
    aiKeyHint: s.aiKeyHint ?? d.aiKeyHint,
  };
}

/**
 * Turns the draft into the payload to save.
 *
 * The hotkeys are normalized on the way out as well as on the way in, because the field records
 * whatever the user's last keystroke produced and the stored form has to be the one the dispatcher
 * compares against.
 */
export function draftToSettings(d: SettingsDraft): Partial<AppSettings> {
  return {
    ...d,
    sessionHotkeyCreate: normalizeHotkey(d.sessionHotkeyCreate),
    sessionHotkeyNext: normalizeHotkey(d.sessionHotkeyNext),
    sessionHotkeyPrev: normalizeHotkey(d.sessionHotkeyPrev),
    sessionHotkeyClose: normalizeHotkey(d.sessionHotkeyClose),
    localTerminalHotkey: normalizeHotkey(d.localTerminalHotkey),
    terminalSearchHotkey: normalizeHotkey(d.terminalSearchHotkey),
    multiInputHotkey: normalizeHotkey(d.multiInputHotkey),
    multiInputStopHotkey: normalizeHotkey(d.multiInputStopHotkey),
  };
}

/** The draft fields the dedicated AI save writes. The key fields are absent: they never ride the section. */
export type AIDraftFields = Pick<
  SettingsDraft,
  | 'aiEnabled' | 'aiDialect' | 'aiConfirmationMode' | 'aiChatScope'
  | 'aiAllowNewConnections' | 'aiMcpRootEnabled' | 'aiBaseUrl' | 'aiModel' | 'aiGuardModel'
  | 'aiHistoryRetentionDays' | 'aiSystemPrompt' | 'aiAlwaysConfirmCommands'
>;

/** The AI slice of the draft, for remembering what was last saved and for putting a refused change back. */
export function aiDraftFields(d: SettingsDraft): AIDraftFields {
  return {
    aiEnabled: d.aiEnabled,
    aiDialect: d.aiDialect,
    aiConfirmationMode: d.aiConfirmationMode,
    aiChatScope: d.aiChatScope,
    aiAllowNewConnections: d.aiAllowNewConnections,
    aiMcpRootEnabled: d.aiMcpRootEnabled,
    aiBaseUrl: d.aiBaseUrl,
    aiModel: d.aiModel,
    aiGuardModel: d.aiGuardModel,
    aiHistoryRetentionDays: d.aiHistoryRetentionDays,
    aiSystemPrompt: d.aiSystemPrompt,
    // A copy, so a refused guardrail edit is put back to what is stored rather than sharing the
    // live array the list editor is still mutating.
    aiAlwaysConfirmCommands: [...d.aiAlwaysConfirmCommands],
  };
}

/** The same slice in the shape the SaveAISettings RPC takes, keyed without the `ai` prefix. */
export function aiSectionFromDraft(d: SettingsDraft): AISettingsSection {
  return {
    enabled: d.aiEnabled,
    dialect: d.aiDialect,
    confirmationMode: d.aiConfirmationMode,
    chatScope: d.aiChatScope,
    allowNewConnections: d.aiAllowNewConnections,
    mcpRootEnabled: d.aiMcpRootEnabled,
    baseUrl: d.aiBaseUrl,
    model: d.aiModel,
    guardModel: d.aiGuardModel,
    historyRetentionDays: d.aiHistoryRetentionDays,
    systemPrompt: d.aiSystemPrompt,
    alwaysConfirmCommands: [...d.aiAlwaysConfirmCommands],
  };
}

/**
 * Whether moving from the mode the dialog opened with to `nextMode` asks the user to confirm less,
 * which is the change the AI save will refuse without the master password.
 *
 * The service owns that gate - this copy exists only so the dialog can put the password field in
 * front of the user before they press Apply instead of after a refusal. It mirrors
 * domain.AISettings.WeakensConfirmation deliberately, unrecognised stored mode included, so the
 * prompt and the gate agree; if this prediction is ever wrong, only the prompt is wrong, and the
 * backend's refusal (which the component also handles) stays the authority.
 */
export function aiWeakensConfirmation(prevMode: string, nextMode: string): boolean {
  if (nextMode === prevMode) return false;
  if (!prevMode) return true;
  return aiConfirmRank(nextMode) > aiConfirmRank(prevMode);
}

function aiConfirmRank(mode: string): number {
  if (mode === 'bypass') return 2;
  if (mode === 'guard') return 1;
  return 0;
}
