// The transcript model behind the AI chat panel.
//
// The backend streams one step of its agent loop per event (start, toolStart, toolDone, answer,
// done, error) and nothing else tells the panel where a turn stands, so the rendering has to be
// derived from that stream alone. Keeping the derivation here - pure, no Svelte, no store - is what
// lets the whole ordering story be tested without a webview.
//
// The kinds are the backend's closed set (internal/domain/ai_events.go). A kind this file does not
// name is ignored rather than guessed at: a newer backend must not reorder or drop the steps an
// older frontend already understands.

/** One `ai:chat` event as it crosses the bridge (AIChatEventDTO in the presentation layer). */
export interface AIChatEvent {
  chatId: string;
  kind: string;
  tool?: string;
  detail?: string;
}

export type AIRowKind = 'user' | 'tool' | 'answer' | 'error';

/**
 * What a tool row stands for right now. A row stays `running` until its own toolDone arrives, and a
 * cancelled send leaves its last row running - the stream never claims the tool finished.
 */
export type AIToolStatus = 'running' | 'done' | 'declined' | 'failed';

export interface AIRow {
  /** Arrival order. Gaps are fine; the panel renders rows in array order. */
  seq: number;
  kind: AIRowKind;
  /** Tool name for a tool row, empty for every other kind. */
  tool: string;
  /**
   * The user's text, a tool's arguments while it runs, the bounded result summary once it does, or
   * the assistant's prose. Never rewritten, never truncated further: the backend already bounded
   * it, and full tool output comes from AIChatHistory instead.
   */
  detail: string;
  status: AIToolStatus | '';
}

export interface AIChatState {
  rows: AIRow[];
  /** True between `start` and the `done` or `error` that ends it; drives the Stop button. */
  turnRunning: boolean;
}

export function emptyAIChatState(): AIChatState {
  return { rows: [], turnRunning: false };
}

/**
 * One step of the transcript, and the whole state after it.
 *
 * Every branch returns a new state (or the identical one when the event changes nothing), because
 * the caller holds this in a Svelte store and re-renders on object identity.
 */
export function applyAIEvent(state: AIChatState, ev: AIChatEvent): AIChatState {
  const detail = ev.detail ?? '';
  const tool = ev.tool ?? '';
  switch (ev.kind) {
    case 'start':
      return { rows: [...state.rows, row(state.rows.length + 1, 'user', '', detail, '')], turnRunning: true };
    case 'toolStart':
      return {
        rows: [...state.rows, row(state.rows.length + 1, 'tool', tool, detail, 'running')],
        turnRunning: true,
      };
    case 'toolDone': {
      const status = classifyToolResult(detail);
      // The events carry no tool-call id, so name plus running state is the only pairing available
      // - and the loop runs a batch in order, so the oldest open row of that name is the one this
      // result answers. An event that matches nothing becomes its own row rather than a silent loss.
      const open = state.rows.findIndex((r) => r.kind === 'tool' && r.tool === tool && r.status === 'running');
      if (open < 0) {
        return { rows: [...state.rows, row(state.rows.length + 1, 'tool', tool, detail, status)], turnRunning: state.turnRunning };
      }
      const rows = state.rows.slice();
      rows[open] = { ...rows[open], detail, status };
      return { rows, turnRunning: state.turnRunning };
    }
    case 'answer':
      return { rows: [...state.rows, row(state.rows.length + 1, 'answer', '', detail, '')], turnRunning: state.turnRunning };
    case 'done':
      return state.turnRunning ? { rows: state.rows, turnRunning: false } : state;
    case 'error':
      return { rows: [...state.rows, row(state.rows.length + 1, 'error', '', detail, '')], turnRunning: false };
    default:
      return state;
  }
}

function row(seq: number, kind: AIRowKind, tool: string, detail: string, status: AIToolStatus | ''): AIRow {
  return { seq, kind, tool, detail, status };
}

/**
 * The two sentences the backend writes when a person, not a bug, stopped the call
 * (domain.ErrAIConfirmDenied and ErrAIConfirmTimeout). They are matched rather than reworded: the
 * panel labels the line and shows the backend's own text inside it.
 */
const USER_REFUSALS = ['the user declined this AI action', 'user confirmation timed out'];

/**
 * Whether a tool result reports success. A refused or failed call comes back as `{"error": "..."}`,
 * which is the only signal the stream carries - the audit row behind the call is not readable from
 * the chat panel.
 */
export function classifyToolResult(detail: string): AIToolStatus {
  let payload: unknown;
  try {
    payload = JSON.parse(detail);
  } catch {
    return 'done';
  }
  const failure =
    payload && typeof payload === 'object' && !Array.isArray(payload)
      ? (payload as { error?: unknown }).error
      : undefined;
  if (typeof failure !== 'string') return 'done';
  return USER_REFUSALS.some((sentence) => failure.includes(sentence)) ? 'declined' : 'failed';
}

/** One entry of AIChatHistory(chatId) - the detached copy of the loop's own transcript. */
export interface AIHistoryMessage {
  role: string;
  content: string;
  toolName?: string;
  /** Id of the call this tool result answers (MessageDTO pairing fields). */
  toolCallId?: string;
  /** The calls an asking assistant turn requested, in the order their results follow. */
  toolCalls?: { id: string; name: string; argsJson?: string }[];
}

/**
 * The unbounded output of the tool row `seq` refers to.
 *
 * An event detail is capped at 240 runes so a 256 KiB command output cannot be pushed into a chat
 * line; the full text lives only in the chat's history. The loop appends a history entry for every
 * call it runs and emits one row per call, both in call order, so the nth tool row named X pairs
 * with the nth history tool message named X.
 */
/**
 * Whether the history a panel already holds can answer for the row `seq` refers to.
 *
 * A chat's history only ever grows, and the pairing above is positional from the front, so a
 * prefix that already contains the nth result cannot contain a wrong one — it either has the entry
 * or it does not. That makes this the whole test for "do we need another read": a transcript that
 * covers this row needs no round trip, and one that does not must never be answered from the
 * capped event detail.
 */
export function hasFullToolOutput(history: AIHistoryMessage[], rows: AIRow[], seq: number): boolean {
  return fullToolOutput(history, rows, seq) !== '';
}

export function fullToolOutput(history: AIHistoryMessage[], rows: AIRow[], seq: number): string {
  const target = rows.find((r) => r.seq === seq);
  if (!target || target.kind !== 'tool') return '';
  const nth = rows.filter((r) => r.kind === 'tool' && r.tool === target.tool && r.seq <= target.seq).length - 1;
  const results = history.filter((m) => m.role === 'tool' && (m.toolName ?? '') === target.tool);
  return results[nth]?.content ?? '';
}

/**
 * Rows for a transcript read back whole - a restored conversation has no event stream behind it.
 *
 * The pairing follows the loop's own order: an asking turn names its calls, and the loop appended
 * their results immediately after in call order, so each following tool message fills the next open
 * row of that turn. The rows this produces pair with fullToolOutput exactly like event-built ones
 * do - same tool names in the same positions - so expanding a restored tool row reads the same
 * entry it would have if the chat had never left memory.
 */
export function historyToRows(messages: AIHistoryMessage[]): AIRow[] {
  const rows: AIRow[] = [];
  const openCalls: AIRow[] = [];
  for (const m of messages) {
    if (m.role === 'user') {
      rows.push(row(rows.length + 1, 'user', '', m.content, ''));
      continue;
    }
    if (m.role === 'assistant') {
      // The prose of an asking turn comes before its calls, matching the live stream: the loop
      // emits the commentary as an answer event and only then the tool rows. Restoring it after
      // the tools would read as a summary of work already done, not the plan that preceded it.
      if (m.content) rows.push(row(rows.length + 1, 'answer', '', m.content, ''));
      for (const call of m.toolCalls ?? []) {
        const callRow = row(rows.length + 1, 'tool', call.name, call.argsJson ?? '', 'running');
        rows.push(callRow);
        openCalls.push(callRow);
      }
      continue;
    }
    if (m.role === 'tool') {
      const status = classifyToolResult(m.content);
      const target = openCalls.shift();
      if (target) {
        target.detail = m.content;
        target.status = status;
      } else {
        rows.push(row(rows.length + 1, 'tool', m.toolName ?? '', m.content, status));
      }
    }
  }
  // A transcript saved mid-cancel could end with a call that never got a result; rendering it as
  // still running would put a spinner in a finished conversation.
  for (const orphan of openCalls) orphan.status = 'done';
  return rows;
}

// Mirrors the aiTool* constants in internal/usecase: the ids come to the frontend over the event
// stream as opaque strings, and the compiler cannot tell us when the backend adds one. An id not
// in this set renders through prettyToolName rather than an i18n key that resolves to nothing.
const TOOL_LABEL_IDS = new Set([
  'exec',
  'remote_list',
  'remote_read',
  'upload',
  'download',
  'open_session',
  'close_session',
  'list_targets',
  'list_connections',
]);

export function toolLabelKey(tool: string): string {
  return TOOL_LABEL_IDS.has(tool) ? `ai.tool.${tool}` : '';
}

export function prettyToolName(tool: string): string {
  return tool.replace(/_/g, ' ');
}
