package domain

import "encoding/json"

// AIMCPProto names the newline-delimited JSON dialect spoken between xQuakShell's MCP door and the
// xqmcpbridge harness bridge. It is carried in every hello and echoed in the hello acknowledgement,
// so a bridge built for a different dialect is refused before it can ask for anything.
const AIMCPProto = "xq-mcp/1"

// The three methods the door answers. They are named once here because the bridge and the door
// are two binaries that must spell them identically, and a method one side invented is invisible
// to the other until a harness times out - the worst shape of drift to discover at runtime.
const (
	AIMethodHello     = "hello"
	AIMethodToolsList = "tools/list"
	AIMethodToolsCall = "tools/call"
)

// AIMCPHello identifies the asking harness. It rides on every request line rather than being sent
// once per connection: the door's check is then stateless per line, and a connection cannot be
// smuggled onto by writing a hello after some other line. LocalRoot is the directory the harness
// stands in - the only local directory its file tools may reach - and AppVersion is the version
// the bridge binary was built for, so the two halves of one release are the only pair that talks.
type AIMCPHello struct {
	Proto      string `json:"proto"`
	AppVersion string `json:"appVersion"`
	Token      string `json:"token"`
	LocalRoot  string `json:"localRoot"`
}

// AIMCPRequest is one line of the wire protocol. ID is kept as raw JSON because the harness may
// number its requests with any JSON value and the answer has to carry exactly what came in.
type AIMCPRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params AIMCPParams     `json:"params"`
	Hello  AIMCPHello      `json:"hello"`
}

// AIMCPParams carries what a method names. Arguments stays raw for the same reason the chat door
// keeps tool arguments as text: the tool that owns the semantics validates them, not the framing.
type AIMCPParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// AIMCPError is a protocol-level refusal - a failed hello, an unknown method - as distinct from a
// tool result that reports its own failure inside the result object. Disconnect says the answer is
// final for this connection: a caller that cannot name itself correctly is not worth another line.
type AIMCPError struct {
	Message    string
	Disconnect bool
}
