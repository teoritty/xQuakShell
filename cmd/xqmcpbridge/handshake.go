package main

import (
	"encoding/json"
	"fmt"

	"xquakshell/internal/domain"
)

// AppVersion must equal the application version this bridge was built with, and the release build
// stamps both halves from the same tag (see the Makefile bridge target and .github/workflows/
// release.yml): the default here is the unstamped development value and must move together with
// the default in internal/presentation/wails/handlers_version.go, because a bridge built against
// one and shipped with the other fails its own handshake at exactly the moment nobody is looking.
var AppVersion = "1.6.0"

// The exit codes are the bridge's whole API to whoever launched it: 0 clean, 2 no endpoint to
// dial, 3 refused at the pairing, 4 built for a different application version.
const (
	exitClean       = 0
	exitNoEndpoint  = 2
	exitAuthRefused = 3
	exitVersionSkew = 4
)

// endpoint is the shape of <vault>/ai/mcp-endpoint.json as the application writes it. TokenFile
// names the file itself so a harness configured with only that path can find the rest; it is
// read rather than trusted for anything, the caller already has the bytes.
type endpoint struct {
	Port      int    `json:"port"`
	Token     string `json:"token"`
	TokenFile string `json:"tokenFile"`
}

func parseEndpoint(raw []byte) (endpoint, error) {
	var ep endpoint
	if err := json.Unmarshal(raw, &ep); err != nil {
		return endpoint{}, fmt.Errorf("the endpoint file is not valid JSON: %w", err)
	}
	if ep.Port <= 0 || ep.Port > 65535 {
		return endpoint{}, fmt.Errorf("the endpoint file names no dialable port")
	}
	return ep, nil
}

// helloAck is what the door answers to the hello method: the dialect it speaks and the version
// it was built as. The version travels in the clear to the bridge on purpose - the bridge needs
// it to write the one error message that tells a user to update both halves at once.
type helloAck struct {
	Proto      string `json:"proto"`
	AppVersion string `json:"appVersion"`
}

// helloLine builds the hello request the bridge sends first. The token and root are the pairing's
// and the working directory's; AppVersion is this binary's link-time stamped version.
func helloLine(token, localRoot string) domain.AIMCPRequest {
	return domain.AIMCPRequest{
		Method: domain.AIMethodHello,
		Hello: domain.AIMCPHello{
			Proto:      domain.AIMCPProto,
			AppVersion: AppVersion,
			Token:      token,
			LocalRoot:  localRoot,
		},
	}
}

// decideHandshake is the entire pairing decision as a pure function: what the user sees and which
// exit code the harness gets. Pinning it here rather than scattering it through the socket code
// is what lets handshake_test.go assert every refusal sentence verbatim.
func decideHandshake(ourVersion, token string, ack *helloAck, ackErr string) (string, int) {
	if token == "" {
		return "no pairing token — enable it in Settings → AI", exitAuthRefused
	}
	if ackErr != "" {
		return ackErr, exitAuthRefused
	}
	if ack == nil {
		return "the application did not answer the handshake", exitNoEndpoint
	}
	if ack.Proto != domain.AIMCPProto {
		return fmt.Sprintf("this bridge speaks %s; the application answered %s", domain.AIMCPProto, ack.Proto), exitVersionSkew
	}
	if ack.AppVersion != ourVersion {
		return fmt.Sprintf("bridge v%s built for app v%s", ourVersion, ack.AppVersion), exitVersionSkew
	}
	return "", exitClean
}
