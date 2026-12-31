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
 * Which live session the reopen targets. Deliberately not appState.activeTabId: that store is
 * only healed by the tile layout's own reconcile, and it happily names a plugin surface or a
 * local terminal. What the user sees is the layout - the active tile's active session tab when
 * one exists, otherwise the first remaining session, so a lost panel lands somewhere real.
 */
export function resolveActiveSessionId(layout: TileLayout, remaining: { sessionId: string }[]): string {
  const live = new Set(remaining.map((s) => s.sessionId));
  const tile = layout.tiles.find((t) => t.id === layout.activeTileId) ?? layout.tiles[0];
  const active = tile?.activeTabId ?? '';
  if (live.has(active)) return active;
  return remaining[0]?.sessionId ?? '';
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

/** Watches the sessions list and re-attaches the panel per plan. Returns the unsubscribe. */
export function startAIAttachmentWatch(): () => void {
  let seen = new Set(get(sessions).map((s) => s.sessionId));
  return sessions.subscribe((list) => {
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
}
