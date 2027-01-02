// Which session, if any, carries the AI panel. This used to be TileGroup-local state keyed by
// sessionId; a session's death left the flag pointing at a dead id and the conversation simply
// vanished from the screen while its transcript stayed alive in the store. As a store it becomes
// something the attachment rules can move - and the settings gate that forbids switching the
// chat mode mid-conversation reads the same single truth.
import { writable } from 'svelte/store';

export const aiPanelOpenFor = writable<string>('');

export function openAIPanelFor(sessionId: string): void {
  aiPanelOpenFor.set(sessionId);
}

export function closeAIPanel(): void {
  aiPanelOpenFor.set('');
}

// A mode flip may only act on chats that are not rendered, so the control is locked while any
// chat door - the session panel or the window-less dock - is open. Switching under a live panel
// would leave one conversation bound to a render slot the other mode never reads.
export function canEditAIChatMode(homeOpen: boolean, panelOpenFor: string): boolean {
  return !homeOpen && panelOpenFor === '';
}
