// e2e only: give a detached-window child its own CDP port and WebView2 profile.
import { readFileSync, writeFileSync } from 'node:fs';
const f = process.argv[2];
let s = readFileSync(f, 'utf8');
const before = `	if d := os.Getenv("XQS_E2E_WEBVIEW_DIR"); d != "" {
		dataPath = d
	}
	if port := os.Getenv("XQS_E2E_CDP_PORT"); port != "" {
		e.AdditionalBrowserArgs = append(e.AdditionalBrowserArgs, "--remote-debugging-port="+port)
	}`;
const after = `	child := false
	for _, a := range os.Args[1:] {
		if a == "--detached-window" {
			child = true
		}
	}
	if d := os.Getenv("XQS_E2E_WEBVIEW_DIR"); d != "" {
		dataPath = d
		if child {
			dataPath = d + "-child"
		}
	}
	if port := os.Getenv("XQS_E2E_CDP_PORT"); port != "" {
		if child {
			port = os.Getenv("XQS_E2E_CHILD_CDP_PORT")
		}
		e.AdditionalBrowserArgs = append(e.AdditionalBrowserArgs, "--remote-debugging-port="+port)
	}`;
const n = s.replaceAll('\r\n', '\n');
if (!n.includes(before)) throw new Error('patch anchor not found');
writeFileSync(f, n.replace(before, after));
console.log('patched');
