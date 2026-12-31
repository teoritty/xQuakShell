// Transcripts of the chat doors that are open, keyed by the chat id the backend stamps on every
// step. Keying by id is what keeps two panels apart: a step from a chat this window did not start
// still lands in the store, under an id nobody here renders, and cannot reorder anyone else's
// conversation.
import { get, writable } from 'svelte/store';
import {
  applyAIEvent,
  emptyAIChatState,
  type AIChatEvent,
  type AIChatState,
  type AIRow,
} from '../lib/ai/chatState';
import { aiChatMode } from './aiChatMode';

export const aiTranscripts = writable<Record<string, AIChatState>>({});

/**
 * The open chat id for each session window.
 *
 * The id survives a panel remount - switching to the file manager and back collapses and
 * re-expands the panel - because the backend keys its transcript, its cancel slot and its event
 * stream by it. An id minted fresh on every mount orphaned the conversation from its own events
 * the moment the panel moved, which is what made the context look reset.
 */
const aiChatIds = writable<Record<string, string>>({});

function mintChatId(sessionId: string): string {
  return `ai-${sessionId}-${Math.random().toString(36).slice(2, 8)}`;
}

// Follow mode keeps exactly one chat per window, under the '' key - the same key the
// window-less home door already mints under, which is what lets the conversation move
// between sessions without ever changing identity.
function bindingKey(sessionId: string): string {
  return get(aiChatMode) === 'follow' ? '' : sessionId;
}

/** The chat id for one session, minted the first time the panel opens for it; one chat per window in follow mode. */
export function ensureAIChatId(sessionId: string): string {
  const key = bindingKey(sessionId);
  const all = get(aiChatIds);
  const existing = all[key];
  if (existing) return existing;
  const id = mintChatId(key);
  aiChatIds.set({ ...all, [key]: id });
  return id;
}

/** The id one session currently renders, or '' when it has none - without minting. */
export function aiChatIdForSession(sessionId: string): string {
  return get(aiChatIds)[bindingKey(sessionId)] ?? '';
}

/**
 * Moves a session's binding to a replacement sessionId, the shape auto-reconnect gives the
 * same connection. Per-session mode only: in follow mode the identity lives under '' and
 * outlives sessions on its own. The transcript is keyed by chatId, so the rows never move -
 * only the door pointing at them does.
 */
export function rehomeAIChatBinding(oldSessionId: string, newSessionId: string): void {
  if (get(aiChatMode) === 'follow') return;
  const all = get(aiChatIds);
  const bound = all[oldSessionId];
  if (!bound) return;
  const next = { ...all, [newSessionId]: bound };
  delete next[oldSessionId];
  aiChatIds.set(next);
}

/** A snapshot of the session→chat map, for the attachment planner to reason over. */
export function currentAIChatBindings(): Record<string, string> {
  return { ...get(aiChatIds) };
}

/**
 * Starts a new conversation in one session's panel: a fresh id, and the old transcript dropped so
 * nothing renders it. The backend's copy under the old id stays reachable through the history
 * file - New chat clears the panel, it does not delete the saved conversation.
 */
export function startNewAIChat(sessionId: string): string {
  const key = bindingKey(sessionId);
  const all = get(aiChatIds);
  const previous = all[key];
  const id = mintChatId(key);
  aiChatIds.set({ ...all, [key]: id });
  if (previous) dropAITranscript(previous);
  return id;
}

/**
 * Points one session window at an existing chat id. The window-less home door mints its chat
 * before any session exists; when the user connects, the session's panel adopts that id instead
 * of minting its own, so the conversation continues in place - same backend transcript, same
 * events, nothing reset.
 */
export function adoptAIChatId(sessionId: string, chatId: string): void {
  const all = get(aiChatIds);
  aiChatIds.set({ ...all, [sessionId]: chatId });
}

/** Replaces one chat's rendered rows wholesale - what a restored conversation needs. */
export function setAITranscriptRows(chatId: string, rows: AIRow[]): void {
  aiTranscripts.update((all) => ({ ...all, [chatId]: { rows, turnRunning: false } }));
}

/** Applies one `ai:chat` step through the pure reducer. */
export function applyAIChatEvent(ev: AIChatEvent | null | undefined): void {
  if (!ev?.chatId || !ev.kind) return;
  aiTranscripts.update((all) => {
    const current = all[ev.chatId] ?? emptyAIChatState();
    const next = applyAIEvent(current, ev);
    // An event whose kind this build does not know comes back identical. Storing it anyway would
    // hand every panel a new object to re-render for nothing.
    if (next === current) return all;
    return { ...all, [ev.chatId]: next };
  });
}

/**
 * Closes a turn the store still has open once its send RPC has settled. The backend emits `done`
 * before its Send returns, so a transcript still running after the call resolved missed that event
 * - and nothing else will close it, leaving the panel shut to the next message. The RPC settling
 * *means* the turn is over, so the terminal transition runs through the same reducer rather than
 * inventing a second close path.
 */
export function endStaleAIChat(chatId: string): void {
  if (!chatId) return;
  aiTranscripts.update((all) => {
    const current = all[chatId];
    if (!current || !current.turnRunning) return all;
    return { ...all, [chatId]: applyAIEvent(current, { chatId, kind: 'done' }) };
  });
}

/** Forgets one chat's rendered rows. Called when New chat replaces the id, never on panel unmount - the transcript is what survives the collapse. */
export function dropAITranscript(chatId: string): void {
  aiTranscripts.update((all) => {
    if (!(chatId in all)) return all;
    const next = { ...all };
    delete next[chatId];
    return next;
  });
}
