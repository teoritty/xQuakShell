package usecase

import (
	"context"
	"encoding/json"
	"fmt"

	"xquakshell/internal/domain"
)

// aiToolListTargets names the one advertised tool with no gate of its own: the listing reads the
// same enabled-settings and scope checks every other call does, but the model cannot act on a
// session it does not know exists, and the name belongs to the same vocabulary the audit rows
// and the tool defs must spell identically.
const aiToolListTargets = "list_targets"

// aiSystemPrompt is deliberately short: every word of it rides on every turn of every chat, and a
// prompt that recites the tool schemas duplicates what the tool definitions already say better.
// What it must carry is the things a model cannot infer from the schema list: that ordinary
// failures are recoverable and must be retried after reading the output (without this, one exit
// code 1 ended real tasks - the loop feeds the failure back, but only the prompt decides whether
// the model uses it), that writes can be refused by policy or by the user, and that a refusal is
// relayed rather than retried. The commentary rule is here for the same reason: the loop streams
// whatever prose the model returns beside its tool calls (runLoop emits it as an answer event),
// but a model left to itself answers with bare calls, and the user watching a red command row with
// no sentence cannot tell a diagnosed failure from a mistake.
const aiSystemPrompt = "You are xQuakShell's assistant, working from the chat panel beside the user's SSH tabs. " +
	"Use the tools to act on their sessions: run commands, list and read remote files, transfer files, open and close sessions. " +
	"When no session is open yet, list_connections and open_session can start a saved connection at the user's request. " +
	"The command and file tools act on SSH sessions only; a session of another protocol (RDP, for example) can be opened and closed but has no shell or file channel, so say that instead of retrying. " +
	"A command that exits non-zero or a tool that reports an error is information, not the end of the task: read the output, work out what went wrong, and try a corrected command. " +
	"Retry transient failures - a timeout, a dropped connection, a busy resource - a few times before giving up and telling the user. " +
	"Before running tools, say in one short sentence what you are about to find out; after a failed action, say in one sentence what failed and what you will try next. Write that commentary in the language the user writes in. " +
	"Write actions can be refused by policy or stopped by the user at a confirmation dialog; when a tool reports a refusal, never retry it behind the user's back - tell them what was refused and why. " +
	"Unless the user names another session, act on the session their tab points at."

// systemPromptWith appends the user's own instructions to the built-in prompt rather than
// replacing it: the built-in carries the invariants the gates rely on the model to honour (a
// refusal is relayed, not retried behind the user's back), and a settings text box must not be
// able to delete them. The ordering states which one wins if they collide.
func systemPromptWith(extra string) string {
	if extra == "" {
		return aiSystemPrompt
	}
	return aiSystemPrompt + "\n\nAdditional instructions from the user, subordinate to the rules above: " + extra
}

// AIToolDefs is the single table of tools both doors hand to the model, built from the broker's
// own tool-name constants so an audit row and the definition the user was shown spell the same
// words. The MCP door reuses this table rather than restating the vocabulary a second time, which
// is also what keeps the two doors from drifting apart on which tool names exist at all.
func AIToolDefs() []domain.AIToolDef {
	sessionProp := `"sessionId":{"type":"string","description":"session to act on; defaults to the tab this chat belongs to"}`
	return []domain.AIToolDef{
		{Name: aiToolExec, Description: "run a shell command in an open SSH session",
			SchemaJSON: fmt.Sprintf(`{"type":"object","properties":{%s,"command":{"type":"string"}},"required":["command"]}`, sessionProp)},
		{Name: aiToolRemoteList, Description: "list one remote directory",
			SchemaJSON: fmt.Sprintf(`{"type":"object","properties":{%s,"path":{"type":"string"}},"required":["path"]}`, sessionProp)},
		{Name: aiToolRemoteRead, Description: "read a small remote file",
			SchemaJSON: fmt.Sprintf(`{"type":"object","properties":{%s,"path":{"type":"string"}},"required":["path"]}`, sessionProp)},
		{Name: aiToolUpload, Description: "copy a file from the local directory this door stands on to the remote host",
			SchemaJSON: fmt.Sprintf(`{"type":"object","properties":{%s,"localPath":{"type":"string"},"remotePath":{"type":"string"}},"required":["localPath","remotePath"]}`, sessionProp)},
		{Name: aiToolDownload, Description: "copy a remote file into the local directory this door stands on",
			SchemaJSON: fmt.Sprintf(`{"type":"object","properties":{%s,"remotePath":{"type":"string"}},"required":["remotePath"]}`, sessionProp)},
		{Name: aiToolOpenSession, Description: "open a connection the user has already saved",
			SchemaJSON: `{"type":"object","properties":{"connectionId":{"type":"string"}},"required":["connectionId"]}`},
		{Name: aiToolCloseSession, Description: "close an open session",
			SchemaJSON: `{"type":"object","properties":{"sessionId":{"type":"string"}},"required":["sessionId"]}`},
		{Name: aiToolListTargets, Description: "list the sessions this chat may act on",
			SchemaJSON: `{"type":"object","properties":{}}`},
		{Name: aiToolListConnections, Description: "list the connections the user has saved, to name one in open_session",
			SchemaJSON: `{"type":"object","properties":{}}`},
	}
}

// runTool answers one model call with the JSON payload that goes back as the tool result. Every
// failure - bad arguments, a policy refusal, a dead session - comes back as {"error": ...} rather
// than aborting the send: the model has to read why an action did not happen so it can tell the
// user, and a loop that died on the first refusal could never have that conversation.
func (s *AIChatService) runTool(ctx context.Context, o domain.AIOrigin, call domain.AIToolCall) string {
	payload, err := s.dispatchTool(ctx, o, call)
	if err != nil {
		return mustJSONPayload(map[string]any{"error": err.Error()})
	}
	return mustJSONPayload(payload)
}

// dispatchTool routes by name with no default arm that could run something: a tool name the model
// invented is answered where it stands, never routed to a nearby tool by resemblance.
func (s *AIChatService) dispatchTool(ctx context.Context, o domain.AIOrigin, call domain.AIToolCall) (any, error) {
	switch call.Name {
	case aiToolExec:
		return s.runExec(ctx, o, call)
	case aiToolRemoteList:
		return s.runRemoteList(ctx, o, call)
	case aiToolRemoteRead:
		return s.runRemoteRead(ctx, o, call)
	case aiToolUpload:
		return s.runUpload(ctx, o, call)
	case aiToolDownload:
		return s.runDownload(ctx, o, call)
	case aiToolOpenSession:
		return s.runOpenSession(ctx, o, call)
	case aiToolCloseSession:
		return s.runCloseSession(ctx, o, call)
	case aiToolListTargets:
		targets, err := s.broker.ListTargets(ctx, o)
		if err != nil {
			return nil, err
		}
		return map[string]any{"targets": targets}, nil
	case aiToolListConnections:
		conns, err := s.broker.ListConnections(ctx)
		if err != nil {
			return nil, err
		}
		return map[string]any{"connections": conns}, nil
	default:
		return nil, fmt.Errorf("unknown tool %q", call.Name)
	}
}

func (s *AIChatService) runExec(ctx context.Context, o domain.AIOrigin, call domain.AIToolCall) (any, error) {
	var args struct {
		SessionID string `json:"sessionId"`
		Command   string `json:"command"`
	}
	if err := decodeToolArgs(call.ArgsJSON, &args); err != nil {
		return nil, err
	}
	if args.Command == "" {
		return nil, fmt.Errorf("exec needs a command")
	}
	res, err := s.broker.Exec(ctx, o, targetSession(o, args.SessionID), args.Command)
	if err != nil {
		return nil, err
	}
	// The exit code is part of the answer even when it is non-zero: the broker already keeps the
	// failing command's output with it, and collapsing that into an error here would have the
	// model retry blind.
	return map[string]any{"exitCode": res.ExitCode, "output": res.Output, "truncated": res.Truncated}, nil
}

func (s *AIChatService) runRemoteList(ctx context.Context, o domain.AIOrigin, call domain.AIToolCall) (any, error) {
	var args struct {
		SessionID string `json:"sessionId"`
		Path      string `json:"path"`
	}
	if err := decodeToolArgs(call.ArgsJSON, &args); err != nil {
		return nil, err
	}
	nodes, err := s.broker.RemoteList(ctx, o, targetSession(o, args.SessionID), args.Path)
	if err != nil {
		return nil, err
	}
	// Only the fields a model decides with: timestamps at second precision and owner names add
	// tokens to every turn and change no decision.
	entries := make([]map[string]any, 0, len(nodes))
	for _, n := range nodes {
		entries = append(entries, map[string]any{"path": n.Path, "name": n.Name, "isDir": n.IsDir, "size": n.Size, "mode": n.Mode})
	}
	return map[string]any{"entries": entries}, nil
}

func (s *AIChatService) runRemoteRead(ctx context.Context, o domain.AIOrigin, call domain.AIToolCall) (any, error) {
	var args struct {
		SessionID string `json:"sessionId"`
		Path      string `json:"path"`
	}
	if err := decodeToolArgs(call.ArgsJSON, &args); err != nil {
		return nil, err
	}
	data, err := s.broker.RemoteRead(ctx, o, targetSession(o, args.SessionID), args.Path)
	if err != nil {
		return nil, err
	}
	// The broker already cut the read at its cap; the content rides as a JSON string and the cap
	// is what bounds it, so no second truncation here needs to guess an encoding.
	return map[string]any{"content": string(data)}, nil
}

func (s *AIChatService) runUpload(ctx context.Context, o domain.AIOrigin, call domain.AIToolCall) (any, error) {
	var args struct {
		SessionID  string `json:"sessionId"`
		LocalPath  string `json:"localPath"`
		RemotePath string `json:"remotePath"`
	}
	if err := decodeToolArgs(call.ArgsJSON, &args); err != nil {
		return nil, err
	}
	if args.LocalPath == "" || args.RemotePath == "" {
		return nil, fmt.Errorf("upload needs a localPath and a remotePath")
	}
	if err := s.broker.Upload(ctx, o, targetSession(o, args.SessionID), args.LocalPath, args.RemotePath); err != nil {
		return nil, err
	}
	return map[string]any{"uploaded": args.RemotePath}, nil
}

func (s *AIChatService) runDownload(ctx context.Context, o domain.AIOrigin, call domain.AIToolCall) (any, error) {
	var args struct {
		SessionID  string `json:"sessionId"`
		RemotePath string `json:"remotePath"`
	}
	if err := decodeToolArgs(call.ArgsJSON, &args); err != nil {
		return nil, err
	}
	if args.RemotePath == "" {
		return nil, fmt.Errorf("download needs a remotePath")
	}
	// The path back is the broker's, not the model's: where a download landed is chosen by the
	// door's local root, and the model only gets to read the answer.
	local, err := s.broker.Download(ctx, o, targetSession(o, args.SessionID), args.RemotePath)
	if err != nil {
		return nil, err
	}
	return map[string]any{"localPath": local}, nil
}

func (s *AIChatService) runOpenSession(ctx context.Context, o domain.AIOrigin, call domain.AIToolCall) (any, error) {
	var args struct {
		ConnectionID string `json:"connectionId"`
	}
	if err := decodeToolArgs(call.ArgsJSON, &args); err != nil {
		return nil, err
	}
	sessionID, err := s.broker.OpenSession(ctx, o, args.ConnectionID)
	if err != nil {
		return nil, err
	}
	return map[string]any{"sessionId": sessionID}, nil
}

func (s *AIChatService) runCloseSession(ctx context.Context, o domain.AIOrigin, call domain.AIToolCall) (any, error) {
	var args struct {
		SessionID string `json:"sessionId"`
	}
	if err := decodeToolArgs(call.ArgsJSON, &args); err != nil {
		return nil, err
	}
	sessionID := targetSession(o, args.SessionID)
	if err := s.broker.CloseSession(ctx, o, sessionID); err != nil {
		return nil, err
	}
	return map[string]any{"closed": sessionID}, nil
}

// decodeToolArgs keeps the parse failure in the model's own vocabulary: the arguments are the
// model's text, and "the tool arguments are not valid JSON" is actionable for it in a way a raw
// encoding/json position error is not.
func decodeToolArgs(raw string, dst any) error {
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		return fmt.Errorf("the tool arguments are not valid JSON: %w", err)
	}
	return nil
}

// targetSession fills an omitted sessionId with the session the asking door is bound to. The door
// already carries that binding from the UI; making the model restate it would only add the chance
// of naming a different one, and the broker's scope check still decides whether that session is
// reachable at all.
func targetSession(o domain.AIOrigin, requested string) string {
	if requested != "" {
		return requested
	}
	return o.SessionID
}

func mustJSONPayload(v any) string {
	raw, err := json.Marshal(v)
	if err != nil {
		// Only reachable if a payload carried something unencodable; the tools build these
		// maps from strings and numbers, so the fallback names the bug rather than hiding it.
		return `{"error":"the tool result could not be encoded"}`
	}
	return string(raw)
}
