// Atomic AI RPC wrappers. One per backend binding, no store access and no orchestration - the chat
// panel's sequencing lives in actions/aiActions.ts.
//
// The backend already maps every domain and use-case failure onto a sentence a person can read
// (handlers_ai.go, aiUserSentences), so these wrappers pass that sentence through unchanged. What
// they decide locally is only *where* it is shown: a failed send belongs in the composer the user is
// looking at, and an answer that reached a request somebody else already answered is not news.
import { callBackend, callBackendVoid } from '../backend/callBackend';
import type { AIChatSummaryDTO } from '../backend/gateway';
import type { AIHistoryMessage } from '../lib/ai/chatState';

/** Refusal of a second send while the first one is still running. */
export const AI_CHAT_BUSY_MESSAGE = 'this chat is still working on its previous message';

/** Not a failure: the user pressed Stop and the send stopped. */
export const AI_CHAT_CANCELLED_MESSAGE = 'the message was cancelled';

/** The one answer for a stale request id, an expired wait, or a window that was not asked. */
export const AI_CONFIRM_GONE_MESSAGE = 'no AI confirmation is waiting for that request';

function messageOf(err: unknown): string {
  return err instanceof Error ? err.message : String(err);
}

/** True when a failed send is the stop the user asked for, which the panel must not show as a failure. */
export function isAIChatCancelledError(err: unknown): boolean {
  return messageOf(err).includes(AI_CHAT_CANCELLED_MESSAGE);
}

/**
 * True when a confirmation answer found nothing waiting for it: another window answered first, the
 * wait ended, or the id belongs to a window that was never asked. One sentence covers all of those
 * so an open request id cannot be probed through the difference, and the panel treats all of them as
 * already-closed - which is why this failure never becomes a toast.
 */
export function isAIConfirmGoneMessage(message: string): boolean {
  return message.includes(AI_CONFIRM_GONE_MESSAGE);
}

/** One broker call put in front of the user (AIConfirmQuestionDTO). */
export interface AIConfirmQuestion {
  requestId: string;
  door: string;
  tool: string;
  argsText: string;
  targetLabel: string;
  sessionId: string;
}

/**
 * Runs one user message through the agent loop. It resolves when the whole turn is over, so the
 * caller awaits it to learn how the send ended; the steps arrive on the way as `ai:chat` events.
 *
 * `targetSessionID` is left empty by callers on purpose: the chat acts through the session it was
 * asked in, and the chat-scope setting in the backend decides how far that reaches.
 */
export async function sendAIMessageRpc(
  chatId: string,
  targetSessionId: string,
  text: string,
  localRoot: string,
): Promise<void> {
  return callBackendVoid('Send AI message', (app) => app.AISendMessage(chatId, targetSessionId, text, localRoot), {
    rethrow: true,
    // Every failure of the user's own send is rendered inline by the panel; a toast carrying the
    // same sentence again would only compete with it.
    silence: () => true,
  });
}

/** Stops the turn running for one chat. Cancelling an idle chat says nothing and is not an error. */
export async function cancelAIChatRpc(chatId: string): Promise<void> {
  return callBackendVoid('Stop AI chat', (app) => app.AICancelChat(chatId));
}

/**
 * The full transcript of one chat, including the unbounded tool outputs an event never carried.
 * The backend hands back a detached copy, so sorting or trimming it here cannot reach the loop.
 */
export async function loadAIChatHistoryRpc(chatId: string): Promise<AIHistoryMessage[]> {
  return callBackend('AI chat history', [], (app) => app.AIChatHistory(chatId));
}

/** One saved conversation as the history dialog lists it (AIChatSummaryDTO). */
export type AIChatSummary = AIChatSummaryDTO;

/**
 * The saved conversations, newest first. An empty list is a real answer; the wrapper distinguishes
 * it from a failed read by rethrowing, so the dialog can say "no saved chats" only when that is
 * what happened.
 */
export async function listAIChatHistoryRpc(): Promise<AIChatSummary[]> {
  return callBackend('AI chat history list', [], (app) => app.AIChatHistoryList(), {
    rethrow: true,
    // The dialog raises the failure next to the list it could not fill; a toast would only
    // compete with it.
    silence: () => true,
  });
}

/**
 * Puts a saved conversation into the open chat. Rethrows so the dialog can name the row it failed
 * on; a busy chat and a vanished saved chat each come back as their own sentence from Go.
 */
export async function restoreAIChatRpc(chatId: string, savedChatId: string): Promise<void> {
  return callBackendVoid('Restore AI chat', (app) => app.AIRestoreChat(chatId, savedChatId), {
    rethrow: true,
    silence: () => true,
  });
}

/**
 * Answers a confirmation. Only the window the question was asked in can answer it, and the backend
 * refuses an answer that arrived after another window's or after the wait ended.
 */
export async function resolveAIConfirmRpc(sessionId: string, requestId: string, allow: boolean): Promise<void> {
  return callBackendVoid('Answer AI confirmation', (app) => app.AIResolveConfirm(sessionId, requestId, allow), {
    rethrow: true,
    silence: isAIConfirmGoneMessage,
  });
}
