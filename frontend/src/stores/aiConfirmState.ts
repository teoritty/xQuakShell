import { writable } from 'svelte/store';
import type { AIConfirmQuestion } from '../api/ai';

export type { AIConfirmQuestion };

/**
 * Broker calls waiting for an answer, app-wide.
 *
 * They live here rather than in the chat panel that shows them because the ask can arrive while
 * that panel is closed - a tool call on behalf of this session does not require the panel to be
 * open, and a question nobody can see would silently become a refusal by timeout.
 */
export const pendingAIConfirms = writable<AIConfirmQuestion[]>([]);

/** Queue a question. The same id twice leaves one entry: an event replay must not stack dialogs. */
export function enqueueAIConfirm(q: AIConfirmQuestion | null | undefined): void {
  if (!q?.requestId || !q.sessionId) return;
  const question: AIConfirmQuestion = {
    requestId: q.requestId,
    door: q.door ?? '',
    tool: q.tool ?? '',
    argsText: q.argsText ?? '',
    targetLabel: q.targetLabel ?? '',
    sessionId: q.sessionId,
  };
  pendingAIConfirms.update((list) => [
    ...list.filter((x) => x.requestId !== question.requestId),
    question,
  ]);
}

/**
 * Take a question down: answered here, answered in another window, or withdrawn by the backend when
 * its wait ended. Removing an id that is not queued is a no-op, so the answer path and the
 * withdrawal event can both run for one request without the dialog flickering back.
 */
export function dropAIConfirm(requestId: string): void {
  pendingAIConfirms.update((list) => list.filter((x) => x.requestId !== requestId));
}
