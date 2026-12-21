package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"

	"xquakshell/internal/domain"
)

// mcpProtocolVersion is the MCP revision this bridge answers as. It names a wire revision of the
// harness side, not of the internal protocol, and it is deliberately not tied to AppVersion: a
// harness pins this number to decide whether to talk at all, and tying it to the application
// release would make every patch release look like a protocol change.
const mcpProtocolVersion = "2024-11-05"

// rpcRequest/rpcResponse are the harness-facing JSON-RPC 2.0 envelope. ID stays raw because the
// harness may use any JSON value and the answer has to carry exactly what came in.
type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// serveStdio is the harness-facing half of the bridge: read JSON-RPC lines, translate each into
// one internal door request, write the answer back. It takes its reader and writer rather than
// the process streams so stdio_test.go can drive a whole round trip in-process. Returns the
// process exit code; a stdin that simply ends is the normal clean exit.
func serveStdio(in io.Reader, out io.Writer, client *doorClient) int {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 0, 64<<10), 4<<20)
	enc := json.NewEncoder(out)
	for scanner.Scan() {
		line := []byte(scanner.Text())
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil {
			// A line that is not JSON-RPC has no id to answer under; the one thing worth doing
			// is not stopping.
			_ = enc.Encode(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "the request line is not valid JSON"}})
			continue
		}
		// Notifications (no id) get no answer - JSON-RPC forbids one - and the initialized
		// notification is the common case of exactly that.
		if len(req.ID) == 0 || string(req.ID) == "null" {
			continue
		}
		resp := answer(req, client)
		if err := enc.Encode(resp); err != nil {
			return exitClean
		}
	}
	return exitClean
}

func answer(req rpcRequest, client *doorClient) rpcResponse {
	switch req.Method {
	case "initialize":
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
			"protocolVersion": mcpProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "xQuakShell", "version": AppVersion},
		}}
	case "tools/list":
		result, errMsg := client.call(req.ID, domain.AIMethodToolsList, domain.AIMCPParams{})
		if errMsg != "" {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32603, Message: errMsg}}
		}
		tools, err := toMCPTools(result)
		if err != nil {
			return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32603, Message: err.Error()}}
		}
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{"tools": tools}}
	case "tools/call":
		return answerToolCall(req, client)
	default:
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: fmt.Sprintf("unknown method %q", req.Method)}}
	}
}

func answerToolCall(req rpcRequest, client *doorClient) rpcResponse {
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "tools/call needs a tool name"}}
	}
	result, errMsg := client.call(req.ID, domain.AIMethodToolsCall, domain.AIMCPParams{Name: params.Name, Arguments: params.Arguments})
	if errMsg != "" {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32603, Message: errMsg}}
	}
	// The door reports a tool failure inside the result as {"error": sentence}. MCP wants that
	// as an is_error result the model sees, not a JSON-RPC error: a refused action is part of the
	// conversation, while a JSON-RPC error usually kills the tool round.
	envelope := map[string]any{}
	if len(result) > 0 {
		if err := json.Unmarshal(result, &envelope); err != nil {
			envelope = map[string]any{"result": string(result)}
		}
	}
	if toolErr, ok := envelope["error"].(string); ok && toolErr != "" {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
			"content": []any{map[string]any{"type": "text", "text": toolErr}},
			"isError": true,
		}}
	}
	return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: map[string]any{
		"content": []any{map[string]any{"type": "text", "text": string(result)}},
		"isError": false,
	}}
}

// doorToolDef is one entry of the door's tools/list answer, and mcpTool the same tool in the
// shape MCP demands: the door speaks "schema" as a string (its own neutral name, the same field
// the chat adapters hand to dialects) while MCP requires "inputSchema" as a JSON object.
type doorToolDef struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Schema      string `json:"schema"`
}

// doorToolList is the door's tools/list result envelope.
type doorToolList struct {
	Tools []doorToolDef `json:"tools"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func toMCPTools(raw json.RawMessage) ([]mcpTool, error) {
	var listed doorToolList
	if err := json.Unmarshal(raw, &listed); err != nil {
		return nil, fmt.Errorf("the tool list was unreadable: %w", err)
	}
	defs := listed.Tools
	out := make([]mcpTool, 0, len(defs))
	for _, d := range defs {
		var schema map[string]any
		if err := json.Unmarshal([]byte(d.Schema), &schema); err != nil {
			return nil, fmt.Errorf("tool %q carries a schema that is not a JSON object", d.Name)
		}
		out = append(out, mcpTool{Name: d.Name, Description: d.Description, InputSchema: schema})
	}
	return out, nil
}
