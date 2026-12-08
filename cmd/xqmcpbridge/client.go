package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net"

	"xquakshell/internal/domain"
)

// doorClient is the bridge's one connection to the application's MCP door. Requests and answers
// are strictly sequential - the harness side is a single stdin loop - so no request multiplexing
// is needed, and the per-line hello (which the door requires anyway) means a half-reused
// connection can never answer for a pair it was not made with.
type doorClient struct {
	conn   net.Conn
	reader *bufio.Reader
	hello  domain.AIMCPHello
}

func newDoorClient(conn net.Conn, hello domain.AIMCPHello) *doorClient {
	return &doorClient{conn: conn, reader: bufio.NewReader(conn), hello: hello}
}

type doorAnswer struct {
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}

// call writes one request line and reads its answer line. The id rides through untouched so the
// stdio layer can map an answer back to the harness request that caused it.
func (c *doorClient) call(id json.RawMessage, method string, params domain.AIMCPParams) (json.RawMessage, string) {
	req := domain.AIMCPRequest{ID: id, Method: method, Params: params, Hello: c.hello}
	raw, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Sprintf("the request could not be encoded: %v", err)
	}
	if _, err := c.conn.Write(append(raw, '\n')); err != nil {
		return nil, fmt.Sprintf("the application connection failed: %v", err)
	}
	line, err := c.reader.ReadBytes('\n')
	if err != nil {
		return nil, fmt.Sprintf("the application closed the connection: %v", err)
	}
	var ans doorAnswer
	if err := json.Unmarshal(line, &ans); err != nil {
		return nil, fmt.Sprintf("the application answered with something unreadable: %v", err)
	}
	return ans.Result, ans.Error
}

// handshake sends the hello method and returns either the acknowledgement or the door's refusal
// sentence. A frame that is neither (an empty answer) comes back as the nil ack, which
// decideHandshake turns into the "did not answer" case.
func (c *doorClient) handshake(token string) (*helloAck, string) {
	req := helloLine(token, c.hello.LocalRoot)
	c.hello = req.Hello
	result, errMsg := c.call(req.ID, req.Method, req.Params)
	if errMsg != "" {
		return nil, errMsg
	}
	if len(result) == 0 {
		return nil, ""
	}
	var ack helloAck
	if err := json.Unmarshal(result, &ack); err != nil {
		return nil, fmt.Sprintf("the handshake answer was unreadable: %v", err)
	}
	return &ack, ""
}
