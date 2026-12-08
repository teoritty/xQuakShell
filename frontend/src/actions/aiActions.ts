// Orchestration for the AI chat panel: pairs the atomic RPCs in api/ai.ts with the stores the panel
// renders, and decides what a failed call means for the dialog or the composer that raised it.
import { writable } from 'svelte/store';
import {
  cancelAIChatRpc,
  isAIChatCancelledError,
  loadAIChatHistoryRpc,
  resolveAIConfirmRpc,
  sendAIMessageRpc,
} from '../api/ai';
import { dropAIConfirm } from '../stores/aiConfirmState';
import type { AIHistoryMessage } from '../lib/ai/chatState';
import { getSettings } from './settingsActions';

/** Whether the AI feature is on; the panel's header button renders only when it is. */
export const aiFeatureEnabled = writable(false);

/**
 * Re-reads the master switch from the vault.
 *
 * It is a read, not a cache: the setting can change while the app runs, and a panel that cached the
 * answer at startup would hide its own button until the application restarted.
 */
export async function refreshAIFeatureEnabled(): Promise<boolean> {
  const settings = await getSettings();
  const enabled = settings?.aiEnabled ?? false;
  aiFeatureEnabled.set(enabled);
  return enabled;
}

/**
 * Runs one user message through the agent loop and answers with what the user should read: the
 * backend's own sentence when the send failed - including "this chat is still working on its
 * previous message", which is a queue the user caused and belongs next to the Send button - and an
 * empty string when the send succeeded or when the user stopped it themselves.
 */
export async function sendAIChat(
  chatId: string,
  text: string,
  localRoot: string,
): Promise<string> {
  try {
    // The target session stays empty: the chat acts through the session it was asked in, and only
    // the chat-scope setting in the backend decides how far that reach goes.
    await sendAIMessageRpc(chatId, '', text, localRoot);
    return '';
  } catch (e) {
    if (isAIChatCancelledError(e)) return '';
    return e instanceof Error ? e.message : String(e);
  }
}

/** Stops the turn running for one chat. An idle chat says nothing back, which is not an error. */
export async function cancelAIChat(chatId: string): Promise<void> {
  await cancelAIChatRpc(chatId);
}

/**
 * Answers a confirmation and always takes its dialog down.
 *
 * The refusal this can get back is "no AI confirmation is waiting for that request" - another
 * window answered first, or the ten-minute wait ended. That is not news the user can act on, and
 * the withdrawal event already removed the question everywhere, so it is swallowed here rather than
 * turned into a second message about a decision that has been made.
 */
export async function answerAIConfirm(sessionId: string, requestId: string, allow: boolean): Promise<void> {
  try {
    await resolveAIConfirmRpc(sessionId, requestId, allow);
  } catch {
    // Nothing to do here. "No confirmation is waiting for that request" is a decision that has
    // already been made elsewhere, and every other failure has already reached the user through the
    // error report in the api layer. What is left is taking the dialog down, which the finally
    // clause does - and the backend's withdrawal event does again for the same id, harmlessly.
  } finally {
    dropAIConfirm(requestId);
  }
}

/** The unbounded tool outputs of one chat, for the rows whose event summary was cut. */
export async function loadAIChatHistory(chatId: string): Promise<AIHistoryMessage[]> {
  return loadAIChatHistoryRpc(chatId);
}
