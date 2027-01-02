// Whether the window's AI chat follows the active connection or stays per session.
// A pure UI preference (no backend settings entry): it changes only what the panel
// renders, never what the backend keys by chatId. Storage is a structural parameter
// rather than the DOM Storage type because tsx has no localStorage at all, and
// because Safari private mode throws out of storage access instead of returning
// null - both shapes have to degrade to the default, not propagate.
import { writable, type Writable } from 'svelte/store';

export type AIChatMode = 'follow' | 'per-session';

export interface AIChatModeStorage {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
}

export const AI_CHAT_MODE_KEY = 'xq.aiChatMode';

const DEFAULT_MODE: AIChatMode = 'follow';

function isAIChatMode(value: unknown): value is AIChatMode {
  return value === 'follow' || value === 'per-session';
}

// The webview always has localStorage; the tsx test environment never does, and a
// module that assumed it would make every store test crash at import time. The
// check goes through `window` rather than `localStorage` because Node 22+ exposes
// localStorage as an experimental getter that warns the moment it is touched.
function defaultStorage(): AIChatModeStorage | null {
  return typeof globalThis.window === 'undefined' ? null : globalThis.localStorage;
}

export function readStoredAIChatMode(storage?: AIChatModeStorage): AIChatMode {
  const s = storage ?? defaultStorage();
  if (!s) return DEFAULT_MODE;
  try {
    const raw = s.getItem(AI_CHAT_MODE_KEY);
    return isAIChatMode(raw) ? raw : DEFAULT_MODE;
  } catch {
    return DEFAULT_MODE;
  }
}

export const aiChatMode: Writable<AIChatMode> = writable(readStoredAIChatMode());

// An unknown value is never written: a corrupted settings control must not strand
// the store in a mode the attachment rules cannot read. Storage failures (private
// mode) are swallowed - the in-memory store still carries the choice for this run.
export function saveAIChatMode(mode: AIChatMode, storage?: AIChatModeStorage): void {
  if (!isAIChatMode(mode)) return;
  aiChatMode.set(mode);
  const s = storage ?? defaultStorage();
  if (!s) return;
  try {
    s.setItem(AI_CHAT_MODE_KEY, mode);
  } catch {
    // Preference keeps working in memory for this session.
  }
}
