// Atomic settings RPC wrappers. `fetchSettings`/`putSettings` are thin
// wrappers around single backend RPC calls, routed through callBackend for
// uniform error handling, but the hotkey/uiScale normalization on both the
// read and write sides is pure input/output shaping and stays inside these
// functions (not lifted to an orchestration layer). No store access here.
import { callBackend, callBackendVoid } from '../backend/callBackend';
import { normalizeHotkey } from '../hotkeys/hotkeys';
import { normalizeUiScalePercent } from '../lib/uiScale';

export interface SessionHotkeysSettings {
  create: string;
  next: string;
  prev: string;
  close: string;
}

export interface AppSettings {
  lockoutEnabled: boolean;
  lockoutIdleMinutes: number;
  lockOnMinimize: boolean;
  terminalFontFamily: string;
  terminalFontSize: number;
  terminalFontColor: string;
  theme: string;
  language: string;
  uiScalePercent: number;
  /** 'hover' or 'always'; see stores/tabCloseButton. */
  tabCloseButton: string;
  pingEnabled: boolean;
  pingMode: string;
  pingIntervalSeconds: number;
  pingIntervalMin: number;
  maxConcurrentPings: number;
  externalEditorPath: string;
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
  // What the endpoint key is allowed to be known by: that one exists, and a tail short enough to
  // tell two of them apart. The key itself has no field here in either direction - settings
  // round-trip through this shape, so a credential field in it would be a credential in the
  // webview - and a new one is written through SetAIKey alone.
  aiKeySet: boolean;
  aiKeyHint: string;
}

export interface AuditEntry {
  id: number;
  timestamp: string;
  category: string;
  sessionId: string;
  connectionId: string;
  connectionName: string;
  host: string;
  username: string;
  input: string;
  redacted: boolean;
}

export interface AuditSessionState {
  logSecretsEnabled: boolean;
}

export const DEFAULT_SESSION_HOTKEYS: SessionHotkeysSettings = {
  create: 'Ctrl+Shift+N',
  next: 'Ctrl+Tab',
  prev: 'Ctrl+Shift+Tab',
  close: 'Ctrl+Shift+Q',
};

/** The conventional binding for a new local terminal, mirroring the Go default. */
export const DEFAULT_LOCAL_TERMINAL_HOTKEY = 'Ctrl+Shift+T';

/** The bindings for the tools that work across terminals, mirroring the Go defaults. */
export const DEFAULT_TERMINAL_TOOL_HOTKEYS = {
  search: 'Ctrl+Shift+F',
  multiInput: 'Alt+M',
  multiInputStop: 'Alt+Shift+M',
};

// `fetchSettings` preserves the original "vault is locked" silence exactly:
// that error is expected during startup before unlock, so it must return
// `null` without reporting via lastError (callBackend's `silence` predicate
// matches the original's case-insensitive substring check).
export async function fetchSettings(): Promise<AppSettings | null> {
  return callBackend(
    'Get settings',
    null,
    async (app) => {
      const s: AppSettings = await app.GetSettings();
      s.sessionHotkeyCreate = normalizeHotkey(s.sessionHotkeyCreate || DEFAULT_SESSION_HOTKEYS.create);
      s.sessionHotkeyNext = normalizeHotkey(s.sessionHotkeyNext || DEFAULT_SESSION_HOTKEYS.next);
      s.sessionHotkeyPrev = normalizeHotkey(s.sessionHotkeyPrev || DEFAULT_SESSION_HOTKEYS.prev);
      s.sessionHotkeyClose = normalizeHotkey(s.sessionHotkeyClose || DEFAULT_SESSION_HOTKEYS.close);
      s.localTerminalHotkey = normalizeHotkey(s.localTerminalHotkey || DEFAULT_LOCAL_TERMINAL_HOTKEY);
      s.terminalSearchHotkey = normalizeHotkey(s.terminalSearchHotkey || DEFAULT_TERMINAL_TOOL_HOTKEYS.search);
      s.multiInputHotkey = normalizeHotkey(s.multiInputHotkey || DEFAULT_TERMINAL_TOOL_HOTKEYS.multiInput);
      s.multiInputStopHotkey = normalizeHotkey(s.multiInputStopHotkey || DEFAULT_TERMINAL_TOOL_HOTKEYS.multiInputStop);
      s.uiScalePercent = normalizeUiScalePercent(s.uiScalePercent);
      return s;
    },
    { silence: (msg) => msg.toLowerCase().includes('vault is locked') },
  );
}

// VersionInfo carries the three distinct versions shown in the About panel (ADR-012):
// the application release, the plugin core version, and the frozen plugin API envelope.
export interface VersionInfo {
  appVersion: string;
  coreVersion: string;
  pluginApiVersion: string;
}

// fetchVersionInfo returns the app/core/pluginApi versions, or null if the backend is
// unavailable (the About panel falls back to placeholders in that case).
export async function fetchVersionInfo(): Promise<VersionInfo | null> {
  return callBackend(
    'Get version info',
    null,
    async (app) => {
      if (!app.GetVersionInfo) return null;
      return (await app.GetVersionInfo()) as VersionInfo;
    },
  );
}

// The AI section as SaveAISettings writes it; field names mirror the generated DTO. The endpoint
// key is not part of it - the section carries policy and endpoint only, the key goes through
// SetAIKey alone.
export interface AISettingsSection {
  enabled: boolean;
  dialect: string;
  confirmationMode: string;
  chatScope: string;
  allowNewConnections: boolean;
  mcpRootEnabled: boolean;
  baseUrl: string;
  model: string;
  guardModel: string;
  /** Days saved chat transcripts are kept; -1 is "never delete". The backend clamps anything else. */
  historyRetentionDays: number;
  /** Extra instructions appended to the built-in system prompt; empty means built-in only. */
  systemPrompt: string;
  /**
   * Commands pinned to the confirmation dialog even in bypass mode. The backend normalizes the
   * list (trim, dedup, caps); an explicit empty array is kept as the user's "pin nothing" choice.
   */
  alwaysConfirmCommands: string[];
}

// Unlike plugin settings, the AI save RPC carries no result DTO with a reauthRequired flag, so the
// refusal to loosen the confirmation policy without the master password reaches the dialog only as
// this fixed sentence - the presentation layer's mapping of domain.ErrAIReauthRequired. Matching it
// is the only branch the dialog can take; the backend remains the one that decides whether a write
// needs the password, and this string only decides whether the section re-asks inline instead of
// raising a toast. If the wording changes on either side, this constant and that mapping move together.
const AI_REAUTH_MESSAGE = 're-enter the master password to loosen the AI confirmation policy';

/** True when a failed AI settings write is the backend asking for the master password. */
export function isAIReauthError(err: unknown): boolean {
  return (err instanceof Error ? err.message : String(err)).includes(AI_REAUTH_MESSAGE);
}

// Rethrows so the AI section drives its own re-auth loop; the re-auth sentence is silenced from the
// global toast because the section renders that one inline, while any other failure both throws and
// reports, as everywhere in this layer.
export async function saveAISettings(ai: AISettingsSection, masterPassword = ''): Promise<void> {
  return callBackendVoid('Save AI settings', (app) => app.SaveAISettings(ai, masterPassword), {
    rethrow: true,
    silence: (msg) => msg.includes(AI_REAUTH_MESSAGE),
  });
}

// Write-only on purpose: there is no matching getter, so the field this comes from is always blank
// and an empty string here is the deliberate "clear the key" action rather than a round-trip that
// lost a value.
export async function setAIKey(key: string): Promise<void> {
  return callBackendVoid('Set AI key', (app) => app.SetAIKey(key), { rethrow: true });
}

// The local-harness pairing as the backend currently has it. The pairing token does travel over
// the bridge, unlike the endpoint key: the block's whole job is to hand the user a snippet to
// paste into a harness, and the token only authorizes a loopback port that exists while pairing
// is switched on. The backend's DTO comment carries the full ruling.
export interface AIPairing {
  mcpRootEnabled: boolean;
  endpointFile: string;
  token: string;
  snippet: string;
}

// The vault-locked error is silenced like fetchSettings' is: the pairing block asks on mount,
// and a locked vault at that moment is the startup state, not a failure to toast.
export async function getPairing(): Promise<AIPairing | null> {
  return callBackend(
    'Get AI pairing',
    null,
    async (app) => {
      if (!app.AIGetPairing) return null;
      return (await app.AIGetPairing()) as AIPairing;
    },
    { silence: (msg) => msg.toLowerCase().includes('vault') },
  );
}

export async function rotatePairingToken(): Promise<void> {
  return callBackendVoid('Rotate AI pairing token', (app) => app.AIRotatePairingToken(), { rethrow: true });
}

export async function putSettings(settings: Partial<AppSettings>): Promise<void> {
  return callBackendVoid('Save settings', (app) => {
    const payload = {
      ...settings,
      sessionHotkeyCreate: normalizeHotkey(settings.sessionHotkeyCreate || DEFAULT_SESSION_HOTKEYS.create),
      sessionHotkeyNext: normalizeHotkey(settings.sessionHotkeyNext || DEFAULT_SESSION_HOTKEYS.next),
      sessionHotkeyPrev: normalizeHotkey(settings.sessionHotkeyPrev || DEFAULT_SESSION_HOTKEYS.prev),
      sessionHotkeyClose: normalizeHotkey(settings.sessionHotkeyClose || DEFAULT_SESSION_HOTKEYS.close),
      localTerminalHotkey: normalizeHotkey(settings.localTerminalHotkey || DEFAULT_LOCAL_TERMINAL_HOTKEY),
      terminalSearchHotkey: normalizeHotkey(settings.terminalSearchHotkey || DEFAULT_TERMINAL_TOOL_HOTKEYS.search),
      multiInputHotkey: normalizeHotkey(settings.multiInputHotkey || DEFAULT_TERMINAL_TOOL_HOTKEYS.multiInput),
      multiInputStopHotkey: normalizeHotkey(settings.multiInputStopHotkey || DEFAULT_TERMINAL_TOOL_HOTKEYS.multiInputStop),
    };
    return app.SaveSettings(payload as AppSettings);
  });
}
