// Session-attachment rules for the AI chat: when a session disappears (closed by the user or
// lost to the network - the watcher cannot and must not care which), the open panel moves. The
// decision is one pure function over a snapshot so every rule of the design's transition table
// is a unit test; the watcher below only snapshots stores and applies the plan.
import { get } from 'svelte/store';
import { sessions } from '../stores/appState';
import { tileLayout } from '../stores/tileLayout';
import { aiPanelOpenFor } from '../stores/aiPanelState';
import { aiHomeOpen } from '../stores/aiHomeState';
import { aiChatMode, type AIChatMode } from '../stores/aiChatMode';
import { adoptAIChatId, currentAIChatBindings, aiTranscripts } from '../stores/aiChatState';
import type { TileLayout } from '../lib/tiles/types';

export interface AIAttachmentSnapshot {
  mode: AIChatMode;
  panelOpenFor: string;
  homeOpen: boolean;
  bindings: Record<string, string>;
  chatsWithRows: Record<string, boolean>;
}

export interface AIAttachmentPlan {
  panelOpenFor: string;
  homeOpen: boolean;
  adopt: { sessionId: string; chatId: string } | null;
  toHome: string;
}

/**
 * The layout's active session tab, or '' when the active tab is not a live session (a plugin
 * surface, a local shell, or an id reconcile has not healed yet). Deliberately not
 * appState.activeTabId: that store is only healed by the tile layout's own reconcile, and it
 * happily names non-session tabs. What the user sees is the layout.
 */
function liveActiveSessionTab(layout: TileLayout, remaining: { sessionId: string }[]): string {
  const live = new Set(remaining.map((s) => s.sessionId));
  const tile = layout.tiles.find((t) => t.id === layout.activeTileId) ?? layout.tiles[0];
  const active = tile?.activeTabId ?? '';
  return live.has(active) ? active : '';
}

/** Which live session the reopen targets: the active session tab, else the first remaining one. */
export function resolveActiveSessionId(layout: TileLayout, remaining: { sessionId: string }[]): string {
  return liveActiveSessionTab(layout, remaining) || remaining[0]?.sessionId || '';
}

export function planAIAttachment(
  removedIds: string[],
  remainingIds: string[],
  activeSessionId: string,
  s: AIAttachmentSnapshot,
): AIAttachmentPlan {
  const inert: AIAttachmentPlan = { panelOpenFor: s.panelOpenFor, homeOpen: s.homeOpen, adopt: null, toHome: '' };
  if (!s.panelOpenFor || !removedIds.includes(s.panelOpenFor)) return inert;

  // In follow mode the window chat lives under '' and never needed the dying session; in
  // per-session mode the departing conversation is the session's own binding.
  const departing = s.mode === 'follow' ? (s.bindings[''] ?? '') : (s.bindings[s.panelOpenFor] ?? '');

  if (remainingIds.length === 0) {
    // No session left: the conversation continues in the window-less dock. Follow mode needs no
    // rebinding - the chat was never on the session - while per-session moves it onto the '' home
    // key, which is exactly the id the dock reads.
    return { panelOpenFor: '', homeOpen: true, adopt: null, toHome: s.mode === 'per-session' ? departing : '' };
  }
  if (!activeSessionId) return inert;

  if (s.mode === 'per-session' && departing && departing !== s.bindings[activeSessionId]) {
    // A session counts as owning a chat only with transcript rows: ensureAIChatId mints on mount,
    // so a bare binding proves nothing and must not block the adoption.
    const own = s.bindings[activeSessionId];
    if (own === undefined || s.chatsWithRows[own] !== true) {
      return { panelOpenFor: activeSessionId, homeOpen: s.homeOpen, adopt: { sessionId: activeSessionId, chatId: departing }, toHome: '' };
    }
  }
  return { panelOpenFor: activeSessionId, homeOpen: s.homeOpen, adopt: null, toHome: '' };
}

/** Watches sessions and the tile layout, re-attaching the panel per plan. Returns the unsubscribe. */
export function startAIAttachmentWatch(): () => void {
  let seen = new Set(get(sessions).map((s) => s.sessionId));
  const offSessions = sessions.subscribe((list) => {
    const now = new Set(list.map((s) => s.sessionId));
    const removed = [...seen].filter((id) => !now.has(id));
    seen = now;
    if (removed.length === 0) return;
    const snap: AIAttachmentSnapshot = {
      mode: get(aiChatMode),
      panelOpenFor: get(aiPanelOpenFor),
      homeOpen: get(aiHomeOpen),
      bindings: currentAIChatBindings(),
      chatsWithRows: Object.fromEntries(
        Object.entries(get(aiTranscripts)).map(([id, state]) => [id, state.rows.length > 0]),
      ),
    };
    const plan = planAIAttachment(removed, list.map((s) => s.sessionId), resolveActiveSessionId(get(tileLayout), list), snap);
    if (plan.adopt) adoptAIChatId(plan.adopt.sessionId, plan.adopt.chatId);
    if (plan.toHome) adoptAIChatId('', plan.toHome);
    aiPanelOpenFor.set(plan.panelOpenFor);
    aiHomeOpen.set(plan.homeOpen);
  });

  // Follow mode: the open panel trails the user's active session tab - one chat follows the
  // connection it is attached to. A non-session tab (surface, local shell) leaves the panel
  // where it is: the chat waits for the next live session rather than jumping at every tab.
  const offLayout = tileLayout.subscribe((layout) => {
    if (get(aiChatMode) !== 'follow') return;
    const panel = get(aiPanelOpenFor);
    if (!panel) return;
    const list = get(sessions);
    if (!list.some((s) => s.sessionId === panel)) return; // removal is the sessions pass's job
    const active = liveActiveSessionTab(layout, list);
    if (active && active !== panel) aiPanelOpenFor.set(active);
  });

  return () => {
    offSessions();
    offLayout();
  };
}
