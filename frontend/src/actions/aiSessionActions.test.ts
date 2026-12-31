// The attachment planner: who lost the panel, and where it must land. Every rule from the
// design's transition table is one named test; the wiring test drives the sessions store the
// way a backend "session lost" event does - never through closeSession().
import { get } from 'svelte/store';
import {
  planAIAttachment,
  resolveActiveSessionId,
  startAIAttachmentWatch,
  type AIAttachmentSnapshot,
} from './aiSessionActions';
import { sessions, type Session } from '../stores/appState';
import { tileLayout } from '../stores/tileLayout';
import { aiPanelOpenFor, openAIPanelFor, closeAIPanel } from '../stores/aiPanelState';
import { aiChatMode } from '../stores/aiChatMode';
import { aiChatIdForSession, ensureAIChatId, currentAIChatBindings, dropAITranscript } from '../stores/aiChatState';
import { aiHomeOpen } from '../stores/aiHomeState';
import { emptyLayout, type TileLayout } from '../lib/tiles/types';

function assert(c: boolean, m: string) {
  if (!c) throw new Error('FAIL: ' + m);
}

function session(id: string): Session {
  return {
    sessionId: id,
    connectionId: 'c-' + id,
    connectionName: id,
    protocol: 'ssh',
    state: 'ready',
    errorMessage: '',
  };
}

function snap(over: Partial<AIAttachmentSnapshot>): AIAttachmentSnapshot {
  return {
    mode: 'per-session',
    panelOpenFor: '',
    homeOpen: false,
    bindings: {},
    chatsWithRows: {},
    ...over,
  };
}

// --- planAIAttachment: per-session ---
{
  const p = planAIAttachment(['sA'], ['sB'], 'sB', snap({
    panelOpenFor: 'sA',
    bindings: { sA: 'cA' },
  }));
  assert(
    p.panelOpenFor === 'sB' && p.adopt !== null && p.adopt.sessionId === 'sB' && p.adopt.chatId === 'cA',
    'a closed session panel reopens on the remaining active session and adopts its conversation',
  );
  assert(p.homeOpen === false && p.toHome === '', 'a remaining session keeps the chat out of the home dock');
  console.log('aiSessionActions: TestClosedSessionPanelReopensOnRemainingActiveSession passed');
}
{
  const p = planAIAttachment(['sA'], ['sB'], 'sB', snap({
    panelOpenFor: 'sA',
    bindings: { sA: 'cA', sB: 'cB' },
    chatsWithRows: { cB: true },
  }));
  assert(
    p.panelOpenFor === 'sB' && p.adopt === null,
    'a remaining session with real rows in its own chat is never displaced by the departing one',
  );
  console.log('aiSessionActions: TestOwnChatWithRowsIsNeverDisplaced passed');
}
{
  const p = planAIAttachment(['sA'], ['sB'], 'sB', snap({
    panelOpenFor: 'sA',
    bindings: { sA: 'cA', sB: 'cEmpty' },
    chatsWithRows: {},
  }));
  assert(
    p.adopt !== null && p.adopt.chatId === 'cA',
    'a bound-but-empty chat (a mounted panel, zero messages) does not count as "has its own chat"',
  );
  console.log('aiSessionActions: TestEmptyBindingDoesNotBlockAdoption passed');
}
{
  const p = planAIAttachment(['sA'], [], '', snap({
    panelOpenFor: 'sA',
    bindings: { sA: 'cA' },
  }));
  assert(
    p.panelOpenFor === '' && p.homeOpen === true && p.toHome === 'cA',
    'closing the last session hands the conversation to the home dock under the empty key',
  );
  console.log('aiSessionActions: TestLastClosedSessionHandsChatToHome passed');
}

// --- planAIAttachment: follow ---
{
  const p = planAIAttachment(['sA'], ['sB'], 'sB', snap({
    mode: 'follow',
    panelOpenFor: 'sA',
    bindings: { '': 'cWindow' },
  }));
  assert(
    p.panelOpenFor === 'sB' && p.adopt === null && p.toHome === '',
    'follow mode never re-binds: the window chat never moved, only the door follows the active session',
  );
  console.log('aiSessionActions: TestFollowModeNeverAdoptsAndAlwaysFollows passed');
}
{
  const p = planAIAttachment(['sA'], [], '', snap({
    mode: 'follow',
    panelOpenFor: 'sA',
    bindings: { '': 'cWindow' },
  }));
  assert(
    p.homeOpen === true && p.toHome === '' && p.panelOpenFor === '',
    'follow mode closing the last session opens the dock on the unchanged window chat',
  );
  console.log('aiSessionActions: TestFollowModeLastCloseOpensDock passed');
}

// --- planAIAttachment: no panel affected ---
{
  const p = planAIAttachment(['sA'], ['sB'], 'sB', snap({ panelOpenFor: '' }));
  assert(p.panelOpenFor === '' && p.adopt === null && !p.homeOpen && p.toHome === '', 'a closed panel produces no plan');
  const q = planAIAttachment(['sA'], ['sB'], 'sB', snap({ panelOpenFor: 'sZ', bindings: { sZ: 'cZ' } }));
  assert(q.panelOpenFor === 'sZ' && q.adopt === null, 'a panel on an untouched session is left exactly where it is');
  console.log('aiSessionActions: TestClosedPanelProducesNoPlan passed');
}

// --- resolveActiveSessionId ---
{
  const layout: TileLayout = {
    ...emptyLayout(),
    tiles: [{ id: 't1', tabs: ['sB', 'surface-9'], activeTabId: 'surface-9' }, { id: 't2', tabs: ['sC'], activeTabId: 'sC' }],
    activeTileId: 't1',
  };
  assert(
    resolveActiveSessionId(layout, [session('sB'), session('sC')]) === 'sB',
    'a non-session active tab (plugin surface) falls back to the first remaining session, never to nothing',
  );
  const dead: TileLayout = { ...emptyLayout(), tiles: [{ id: 't1', tabs: ['sGone'], activeTabId: 'sGone' }], activeTileId: 't1' };
  assert(
    resolveActiveSessionId(dead, [session('sB'), session('sC')]) === 'sB',
    'a stale active tab pointing at a dead session falls back to the first remaining session',
  );
  assert(resolveActiveSessionId(emptyLayout(), []) === '', 'no sessions at all resolves to the empty id');
  const live: TileLayout = { ...emptyLayout(), tiles: [{ id: 't1', tabs: ['sB', 'sC'], activeTabId: 'sC' }], activeTileId: 't1' };
  assert(resolveActiveSessionId(live, [session('sB'), session('sC')]) === 'sC', 'a live active session tab wins outright');
  console.log('aiSessionActions: resolveActiveSessionId passed');
}

// --- wiring: a session lost by the backend, not closed by the user ---
{
  const stopWatch = startAIAttachmentWatch();
  aiChatMode.set('per-session');
  sessions.set([session('sA'), session('sB')]);
  const cA = ensureAIChatId('sA');
  openAIPanelFor('sA');

  // The event path removes the session from the store without any closeSession call.
  sessions.set([session('sB')]);
  assert(get(aiPanelOpenFor) === 'sB', 'a lost session moves the open panel to the remaining one');
  assert(
    aiChatIdForSession('sB') === cA,
    'and the departing conversation is adopted by the remaining session',
  );
  assert(get(aiHomeOpen) === false, 'with a session left, the home dock stays closed');

  sessions.set([]);
  assert(get(aiPanelOpenFor) === '', 'closing the last one closes the session panel');
  assert(get(aiHomeOpen) === true, 'and opens the home dock');
  assert(
    currentAIChatBindings()[''] === cA,
    'the conversation lands on the home key: same chatId, restorable transcript',
  );

  stopWatch();
  aiHomeOpen.set(false);
  closeAIPanel();
  dropAITranscript(cA);
  aiChatMode.set('follow');
  sessions.set([]);
  console.log('aiSessionActions: TestLostSessionStillTriggersAttachment passed');
}

// --- follow mode: the open panel follows the active session tab ---
{
  const stopWatch = startAIAttachmentWatch();
  aiChatMode.set('follow');
  sessions.set([session('sA'), session('sB')]);
  const layout = (activeTab: string): TileLayout => ({
    ...emptyLayout(),
    tiles: [{ id: 't1', tabs: ['sA', 'sB'], activeTabId: activeTab }],
    activeTileId: 't1',
  });
  tileLayout.set(layout('sA'));
  const windowChat = ensureAIChatId('sA');
  openAIPanelFor('sA');

  tileLayout.set(layout('sB'));
  assert(get(aiPanelOpenFor) === 'sB', 'follow mode: activating another session tab moves the open panel there');
  assert(aiChatIdForSession('sB') === windowChat, 'and the panel still renders the one window chat');

  tileLayout.set(layout('surface-1'));
  assert(
    get(aiPanelOpenFor) === 'sB',
    'activating a non-session tab leaves the panel where it is: the chat waits for the next live session',
  );

  stopWatch();
  closeAIPanel();
  sessions.set([]);
  tileLayout.set(emptyLayout());
  console.log('aiSessionActions: TestFollowPanelFollowsActiveTab passed');
}
