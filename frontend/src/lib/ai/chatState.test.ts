// The reducer that turns the backend's chat event stream into the rows the panel renders. Every
// case below states the whole expected row list, not just its length: the ordering of a transcript
// is the feature, and a reducer that gets an entry wrong has to fail here rather than render
// something plausible.
import assert from 'node:assert/strict';
import {
  applyAIEvent,
  classifyToolResult,
  emptyAIChatState,
  fullToolOutput,
  hasFullToolOutput,
  type AIChatEvent,
  type AIChatState,
  type AIRow,
} from './chatState';

function ev(over: Partial<AIChatEvent>): AIChatEvent {
  return { chatId: 'ai-s1-abc123', kind: 'start', ...over };
}

function row(over: Partial<AIRow>): AIRow {
  return { seq: 1, kind: 'user', tool: '', detail: '', status: '', ...over };
}

function run(state: AIChatState, events: AIChatEvent[]): AIChatState {
  return events.reduce((acc, e) => applyAIEvent(acc, e), state);
}

// A tool row that never got its result stays running: the panel shows it as work in progress, and
// inventing a completion would hide a turn that is still going.
const afterStart = applyAIEvent(emptyAIChatState(), ev({ kind: 'start', detail: 'list the files' }));
assert.deepEqual(afterStart.rows, [row({ seq: 1, kind: 'user', detail: 'list the files' })]);
assert.equal(afterStart.turnRunning, true, 'start opens the turn');

const afterToolStart = applyAIEvent(afterStart, ev({ kind: 'toolStart', tool: 'exec', detail: '{"command":"ls"}' }));
assert.deepEqual(afterToolStart.rows, [
  row({ seq: 1, kind: 'user', detail: 'list the files' }),
  row({ seq: 2, kind: 'tool', tool: 'exec', detail: '{"command":"ls"}', status: 'running' }),
]);

// toolDone flips the row that is already there instead of appending a second one, and the args
// give way to the result summary.
const beforeFlip = afterToolStart;
const afterFlip = applyAIEvent(afterToolStart, ev({ kind: 'toolDone', tool: 'exec', detail: 'notes.txt' }));
assert.deepEqual(afterFlip.rows, [
  row({ seq: 1, kind: 'user', detail: 'list the files' }),
  row({ seq: 2, kind: 'tool', tool: 'exec', detail: 'notes.txt', status: 'done' }),
]);
assert.equal(beforeFlip.rows[1].status, 'running', 'the reducer must not mutate the state it was given');
assert.equal(beforeFlip.rows[1].detail, '{"command":"ls"}', 'the args survive in the previous state');

// Two calls of one tool: the results pair oldest-first, which is the order the loop runs them in.
const twice = run(emptyAIChatState(), [
  ev({ kind: 'toolStart', tool: 'remoteRead', detail: 'a' }),
  ev({ kind: 'toolStart', tool: 'remoteRead', detail: 'b' }),
  ev({ kind: 'toolDone', tool: 'remoteRead', detail: 'first' }),
  ev({ kind: 'toolDone', tool: 'remoteRead', detail: 'second' }),
]);
assert.deepEqual(twice.rows, [
  row({ seq: 1, kind: 'tool', tool: 'remoteRead', detail: 'first', status: 'done' }),
  row({ seq: 2, kind: 'tool', tool: 'remoteRead', detail: 'second', status: 'done' }),
]);

// A result never flips a running row of a different tool name.
const otherTool = run(emptyAIChatState(), [
  ev({ kind: 'toolStart', tool: 'exec', detail: 'ls' }),
  ev({ kind: 'toolDone', tool: 'upload', detail: 'sent' }),
]);
assert.deepEqual(otherTool.rows, [
  row({ seq: 1, kind: 'tool', tool: 'exec', detail: 'ls', status: 'running' }),
  row({ seq: 2, kind: 'tool', tool: 'upload', detail: 'sent', status: 'done' }),
], 'an unmatched toolDone lands as its own row instead of completing someone else\'s');

// A refusal the user caused is not a tool failure: the payload shape says it is an error, the
// backend's own sentence says who stopped it.
assert.equal(classifyToolResult('{"error":"the user declined this AI action"}'), 'declined');
assert.equal(classifyToolResult('{"error":"user confirmation timed out"}'), 'declined');
assert.equal(classifyToolResult('{"error":"path is outside the directory"}'), 'failed');
assert.equal(classifyToolResult('{"ok":true}'), 'done');
assert.equal(classifyToolResult('plain text result'), 'done');

const refused = applyAIEvent(
  applyAIEvent(emptyAIChatState(), ev({ kind: 'toolStart', tool: 'exec', detail: 'rm -rf /' })),
  ev({ kind: 'toolDone', tool: 'exec', detail: '{"error":"the user declined this AI action"}' })
);
assert.equal(refused.rows[0].status, 'declined', 'a declined call renders as a labelled refusal line');
assert.equal(refused.rows[0].detail, '{"error":"the user declined this AI action"}', 'the backend sentence is shown as-is');

// An error event appends the sentence the backend mapped, closes the turn, and leaves the earlier
// rows exactly where they were.
const errored = run(emptyAIChatState(), [
  ev({ kind: 'start', detail: 'do the thing' }),
  ev({ kind: 'toolStart', tool: 'exec', detail: 'ls' }),
  ev({ kind: 'error', detail: 'AI operations unavailable: unlock the vault first' }),
]);
assert.deepEqual(errored.rows, [
  row({ seq: 1, kind: 'user', detail: 'do the thing' }),
  row({ seq: 2, kind: 'tool', tool: 'exec', detail: 'ls', status: 'running' }),
  row({ seq: 3, kind: 'error', detail: 'AI operations unavailable: unlock the vault first' }),
]);
assert.equal(errored.turnRunning, false, 'an error closes the turn');

// A kind this build does not know is dropped without touching the transcript: the closed set lives
// in the backend, and a newer backend must not reorder or lose the steps an older frontend can see.
const withUnknown = run(emptyAIChatState(), [
  ev({ kind: 'start', detail: 'hello' }),
  ev({ kind: 'toolStart', tool: 'exec', detail: 'ls' }),
  ev({ kind: 'somethingNew', detail: 'ignored' }),
  ev({ kind: 'toolDone', tool: 'exec', detail: 'done' }),
]);
assert.deepEqual(withUnknown.rows, [
  row({ seq: 1, kind: 'user', detail: 'hello' }),
  row({ seq: 2, kind: 'tool', tool: 'exec', detail: 'done', status: 'done' }),
]);
assert.equal(applyAIEvent(afterFlip, ev({ kind: 'somethingNew' })), afterFlip, 'an unknown kind returns the same state');

// The prose arrives before the turn closes: answer adds the line, done says the loop stopped.
const answered = run(emptyAIChatState(), [
  ev({ kind: 'answer', detail: 'There are 3 files.' }),
]);
assert.deepEqual(answered.rows, [row({ seq: 1, kind: 'answer', detail: 'There are 3 files.' })]);
assert.equal(answered.turnRunning, false, 'an answer alone does not open a turn');
const answeredTurn = applyAIEvent(answered, ev({ kind: 'done' }));
assert.equal(answeredTurn, answered, 'a done for a chat that is not running changes nothing');
const openTurn = applyAIEvent(emptyAIChatState(), ev({ kind: 'start', detail: 'hi' }));
assert.equal(applyAIEvent(openTurn, ev({ kind: 'answer', detail: 'yo' })).turnRunning, true, 'the turn stays open until done');
assert.equal(applyAIEvent(openTurn, ev({ kind: 'done' })).turnRunning, false, 'done closes the turn');

// A cancelled or unanswered running row is still running after done: nothing in the stream says it
// finished, and claiming otherwise would show a lie about work that never ran.
const cancelled = run(emptyAIChatState(), [
  ev({ kind: 'start', detail: 'go' }),
  ev({ kind: 'toolStart', tool: 'exec', detail: 'sleep 100' }),
  ev({ kind: 'done' }),
]);
assert.equal(cancelled.rows[1].status, 'running', 'done does not pretend a running tool finished');

// The event stream caps a tool detail at 240 runes; the full output is only in the history, and
// the pairing is positional per tool name.
const rowsForFull = [
  row({ seq: 1, kind: 'tool', tool: 'exec', detail: 'trunc…', status: 'done' }),
  row({ seq: 2, kind: 'tool', tool: 'upload', detail: 'trunc…', status: 'done' }),
  row({ seq: 3, kind: 'tool', tool: 'exec', detail: 'trunc…', status: 'done' }),
];
const history = [
  { role: 'assistant', content: '', toolName: '' },
  { role: 'tool', content: 'first full output', toolName: 'exec' },
  { role: 'tool', content: 'upload full output', toolName: 'upload' },
  { role: 'tool', content: 'second full output', toolName: 'exec' },
];
assert.equal(fullToolOutput(history, rowsForFull, 1), 'first full output');
assert.equal(fullToolOutput(history, rowsForFull, 3), 'second full output');
assert.equal(fullToolOutput(history, rowsForFull, 2), 'upload full output');
assert.equal(fullToolOutput([], rowsForFull, 1), '', 'no history means no full output, not a crash');

// A panel that read the history while the first tool was open holds only a prefix of it: the
// history grows with every turn, so a row for a tool that ran later is NOT covered by what is in
// hand, and opening it has to trigger a fresh read. Deciding this by "have we read once already"
// is what silently dies on the second row of the second turn.
const prefix = history.slice(0, 3);
assert.equal(hasFullToolOutput(prefix, rowsForFull, 1), true, 'the first exec row is covered by the prefix');
assert.equal(hasFullToolOutput(prefix, rowsForFull, 2), true, 'the upload row is covered by the prefix');
assert.equal(
  hasFullToolOutput(prefix, rowsForFull, 3),
  false,
  'a tool that ran after the history was read is not covered by that read'
);
assert.equal(hasFullToolOutput(history, rowsForFull, 3), true, 'once re-read, the later row is covered');
assert.equal(hasFullToolOutput([], rowsForFull, 1), false, 'an empty history covers nothing');
assert.equal(hasFullToolOutput(history, [row({ seq: 1, kind: 'user', detail: 'x' })], 1), false, 'a non-tool row is never covered');
assert.equal(fullToolOutput(history, rowsForFull, 4), '', 'a row that is not there has no output');
assert.equal(fullToolOutput(history, [row({ seq: 1, kind: 'user', detail: 'x' })], 1), '', 'a non-tool row has no output');

console.log('chatState.test.ts passed');
