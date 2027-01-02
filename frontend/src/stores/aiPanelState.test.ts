// The panel-open flag moved from TileGroup-local state to a store so the attachment
// rules can move it when a session dies; these pins cover the store contract and the
// settings gate that reads it.
import { get } from 'svelte/store';
import { aiPanelOpenFor, openAIPanelFor, closeAIPanel, canEditAIChatMode } from './aiPanelState';

function assert(c: boolean, m: string) {
  if (!c) throw new Error('FAIL: ' + m);
}

assert(get(aiPanelOpenFor) === '', 'no panel is open before anything opens one');
openAIPanelFor('s-1');
assert(get(aiPanelOpenFor) === 's-1', 'openAIPanelFor records which session carries the panel');
openAIPanelFor('s-2');
assert(get(aiPanelOpenFor) === 's-2', 'one window carries at most one session panel: opening another moves the flag');
closeAIPanel();
assert(get(aiPanelOpenFor) === '', 'closeAIPanel returns the flag to closed');
console.log('aiPanelState: open/close passed');

assert(canEditAIChatMode(false, '') === true, 'the mode toggle is editable while no chat is on screen');
assert(canEditAIChatMode(true, '') === false, 'an open home dock chat locks the mode toggle');
assert(canEditAIChatMode(false, 's-1') === false, 'an open session panel locks the mode toggle');
assert(canEditAIChatMode(true, 's-1') === false, 'either door open is enough to lock the toggle');
console.log('aiPanelState: canEditAIChatMode passed');
