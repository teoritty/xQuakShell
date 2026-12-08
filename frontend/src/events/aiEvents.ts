// The three events the AI chat door emits, latched into stores the moment they arrive.
//
// They are subscribed app-wide rather than by the panel that renders them: a tool call waiting for
// confirmation can be raised for a session whose panel is closed, and a chat step belongs to the
// chat id it names, not to whichever panel happens to be listening.
import type { getRuntime } from '../backend/context';
import type { AIChatEvent } from '../lib/ai/chatState';
import type { AIConfirmQuestion } from '../api/ai';
import { applyAIChatEvent } from '../stores/aiChatState';
import { dropAIConfirm, enqueueAIConfirm } from '../stores/aiConfirmState';

export function subscribeAIEvents(rt: NonNullable<ReturnType<typeof getRuntime>>): void {
  rt.EventsOn('ai:chat', (data: AIChatEvent) => applyAIChatEvent(data));

  rt.EventsOn('AIConfirmRequired', (data: AIConfirmQuestion) => enqueueAIConfirm(data));

  // Sent however the wait ended - answered here, answered in another window, or timed out - so a
  // dialog can never be approved after the action it asks about has already been decided.
  rt.EventsOn('AIConfirmClosed', (data: { requestId: string }) => {
    if (!data?.requestId) return;
    dropAIConfirm(data.requestId);
  });
}
