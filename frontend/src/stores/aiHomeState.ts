// Whether the window-less AI chat dock is open. It is a store rather than an App-local flag so the
// top-bar button (inside TopBarActions) and the dock (in the layout, under App) can share it
// without a prop chain across three components - and so the dock's open state survives the button
// vanishing when the first connection window appears: the session appearing must never close a
// conversation the user is in the middle of.
import { get, writable } from 'svelte/store';
import { adoptAIChatId, ensureAIChatId } from './aiChatState';
import { aiChatMode } from './aiChatMode';

export const aiHomeOpen = writable(false);

/**
 * Hands the window-less chat over to a session window the moment one appears: the session panel
 * adopts the home chat's id, and the dock closes because the conversation moved there, not a copy
 * of it. Answers true only when a handover actually happened, so the caller can open the AI column
 * on the same beat - and later sessions never steal the chat a second time. In follow mode there
 * is nothing to adopt - every session already reads the one window chat - and seeding a
 * per-session binding "harmlessly" here would surface after a later mode flip as a stale chat the
 * session never chose, whose transcript rows would mark it as owning a chat and disable adoption
 * for it forever.
 */
export function handoverAIHomeTo(sessionId: string): boolean {
  if (!get(aiHomeOpen)) return false;
  if (get(aiChatMode) !== 'follow') adoptAIChatId(sessionId, ensureAIChatId(''));
  aiHomeOpen.set(false);
  return true;
}
