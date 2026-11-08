// Patches a COPY of go-webview2's pkg/edge/chromium.go for the detached-window UI e2e (run.ps1).
//
// Wails offers no way to pass WebView2 browser arguments, and its loader clears the WEBVIEW2_*
// environment variables, so remote debugging is switched on here instead, from XQS_E2E_* variables:
// XQS_E2E_CDP_PORT / XQS_E2E_WEBVIEW_DIR for the main window and XQS_E2E_CHILD_CDP_PORT plus a
// "-child" profile for a detached window. Two processes may share a WebView2 profile only with
// identical browser arguments, and two different debugging ports are not identical.
import { readFileSync, writeFileSync } from 'node:fs';

const file = process.argv[2];
const src = readFileSync(file, 'utf8').replaceAll('\r\n', '\n');
const anchor = '\tbrowserArgs := strings.Join(e.AdditionalBrowserArgs, " ")';
const block = `	child := false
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
	}
`;
if (src.includes('XQS_E2E_CHILD_CDP_PORT')) {
  console.log('already patched');
  process.exit(0);
}
if (!src.includes(anchor)) {
  console.error('patch anchor not found: go-webview2 changed; update patch-gowv2.mjs');
  process.exit(1);
}
writeFileSync(file, src.replace(anchor, block + anchor));
console.log('patched');
