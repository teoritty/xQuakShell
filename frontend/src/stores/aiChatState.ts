// Transcripts of the chat doors that are open, keyed by the chat id the backend stamps on every
// step. Keying by id is what keeps two panels apart: a step from a chat this window did not start
// still lands in the store, under an id nobody here renders, and cannot reorder anyone else's
// conversation.
import { writable } from 'svelte/store';
import { applyAIEvent, emptyAIChatState, type AIChatEvent, type AIChatState } from '../lib/ai/chatState';

export const aiTranscripts = writable<Record<string, AIChatState>>({});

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

/** Forgets one chat: its id is minted per panel mount and never comes back, so nothing would read it again. */
export function dropAITranscript(chatId: string): void {
  aiTranscripts.update((all) => {
    if (!(chatId in all)) return all;
    const next = { ...all };
    delete next[chatId];
    return next;
  });
}
