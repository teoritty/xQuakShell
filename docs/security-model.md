# Plugin Security Model

This document summarizes how xQuakShell constrains out-of-process plugins.

## Trust model, and what it does not cover

Read this section before the rest of the document, because it bounds everything in it.

A plugin is a native executable the host starts as a child process, running as the user who started
xQuakShell. **On Windows and Linux the operating system now confines it. On macOS it does not.**

| Platform | Confinement | Files | Network |
|---|---|---|---|
| Windows | AppContainer, per plugin instance | own install tree and own instance data directory; nothing else | none at all — no capability SID is granted, so outbound, inbound and loopback are all denied |
| Linux, kernel 6.7+ | Landlock ABI 4+ | as above, plus read-only system paths a dynamically linked binary needs | TCP bind and connect denied; **UDP and raw sockets are not covered** |
| Linux, kernel 5.13–6.6 | Landlock ABI 1–3 | as above | **not covered at all** |
| Linux without Landlock | none | — | — |
| macOS | none | — | — |

Each plugin's row in Settings reports which of these its running processes are actually behind, and
the wording is chosen to avoid overstating: Windows says *sandboxed*, Linux says *sandboxed (files
only)*, everything else says *not sandboxed* and gives a reason. The mode is written to the audit
log on every plugin start, including — especially — when the answer is that there is no sandbox.

Where the platform can confine a plugin and the attempt fails, **the plugin does not start.** That
is deliberate and it is the point of the whole design: a sandbox that quietly fell back to an
unrestricted process whenever it broke would keep reporting success while protecting nobody, for
whichever fraction of users hit the breakage. The escape hatch is an explicit setting
(`allowUnsandboxedFallback`, off by default) for someone whose machine the confinement will not work
on; a start taken under it is logged at warning level and reports its mode as *disabled*.

Where the platform cannot confine a plugin at all, it starts exactly as it always did. That is not a
failure and needs no opt-in.

### What is still outside the boundary

The confinement covers the plugin's own filesystem syscalls, and on Windows its sockets. It does not
cover:

- **UDP and raw sockets on Linux.** Landlock has no rule for them at any ABI. Nothing in the plugin
  contract needs a socket — the host dials on the plugin's behalf — but a compromised plugin on
  Linux can still reach the network.
- **Anything on macOS.** A plugin there can read and write any file the user can, including
  `~/.ssh`, and open its own sockets.
- **Reading the memory of other processes running as the same user**, subject to OS defaults
  (`ptrace_scope` on Linux). An AppContainer's lowered integrity level blocks this on Windows; a
  Landlock domain does not.

What the capability system is, and remains: **a gate on the IPC boundary, plus install-time consent
and an audit trail.** Every plugin→host call — `fs.*`, `net.dial`, `vault.getSecret`, `channel.open`
— is checked against the manifest, and denied calls are logged without secret material. That gate
governs what the host does *for* a plugin; the OS confinement governs what the plugin does *itself*.
They are separate boundaries and both are needed.

**Installing a plugin is still a decision about trust.** The consent screen reports what a plugin has
declared, and thereby what the host will do for it. On a confined platform the plugin can no longer
reach your SSH keys behind the host's back; on macOS it can. Install plugins whose authors you
trust.

### What the vault is worth against a malicious plugin

Vault contents are encrypted at rest (age + scrypt) and the master password exists only in host
memory while unlocked, so a plugin cannot read `vault.age` on its own, and `vault.getSecret` is
gated and audited.

On Windows and Linux the vault file is now outside everything a plugin process can open. On macOS,
and on a Linux kernel without Landlock, a process running as the user is in a position to attack the
host process itself, and the vault's confidentiality against an installed malicious plugin rests on
the same-user boundary rather than on the cryptography.

### How this section is maintained

It describes the current build, not an intention. If it says a platform confines a plugin, that
build does; if a row says *none*, there is none. macOS is deliberately out of scope and is expected
to stay in that row.

## Session protocols

- Every contributed `connectionProtocols[].id` must appear in `capabilities.session.connectProtocols`.
- `session.connect` is rejected at runtime when the connection protocol is not declared for the target plugin.
- Full session lifecycle and IPC payloads: [plugin-api.md — Session plugin lifecycle](./plugin-api.md#session-plugin-lifecycle).

- **`session.connect.fields`** contains only keys declared in the plugin manifest for that protocol. Undeclared field ids are rejected before the RPC is sent.

- Secret field values are resolved by the host at connect time; plugins must not call `vault.getSecret` for manifest-declared connection fields.

## Connection field secrets
Declarative connection fields replace most ad-hoc secret access for session plugins:

| Concern | Behavior |
|---------|----------|
| Declaration | `secret: true` on field def; `password` type requires `secret: true` |
| Storage | Plaintext secret bytes in `VaultData.pluginSecrets`; connection holds opaque ref `secret:<connId>.<fieldId>` |
| Encryption at rest | Whole vault file encrypted (age + scrypt); same boundary as SSH passwords |
| UI | Secret values never round-trip to the frontend after save |
| Connect | Host resolves secrets once per `session.connect` / reconnect; values passed in RPC `fields` map |
| Audit | `session.connect` logged with field **count** only (ring buffer + existing vault audit patterns); no secret values |
| Validation | Host validates field values on save (required, pattern, options, size, checkbox encoding) |
| Empty secret | Submitting empty string for a secret field removes the stored secret |
| Uninstall | Plugin uninstall blocked while any connection uses one of its protocol ids |

Plugins should treat `fields` as session-scoped credentials: do not persist them under `${pluginData}` unless the user explicitly opts in via a non-secret field.

## Capability gate

Every plugin→core RPC passes through a manifest-driven gate. Methods such as `fs.read`, `vault.getConnection`, `vault.getSecret`, `events.publish`, and `net.dial` require matching entries in `plugin.json` `capabilities`.

Denied calls return `ErrCapabilityDenied` and are audit-logged without secret material. Policy denials (unknown method, disallowed capability, blocked resolved IP) use `-32001`. Transport and dial failures after policy checks use `-32603` without leaking host/port details in plugin-visible messages.

The gate also applies a version check: a method mapped to an above-baseline capability feature is allowed only if the plugin negotiated a version that reaches it (ADR-012). The capability grant remains the authorization boundary; the version check is additive.

## AI operations (ADR-025)

An AI integration drives the user's real sessions from two places at once: a chat panel inside the
session window, and an external MCP harness (Claude Code and any other MCP client) talking to the
running application. Full decision and rationale: [adr/025-ai-operations-broker.md](adr/025-ai-operations-broker.md).

**Principal added**: a remote LLM, driven by text that includes output of the very machines it is
allowed to touch. Prompt injection through remote logs, file contents and command responses is the
primary attack here, not a hypothetical one — so this section is written from the assumption that the
requester is hostile, and every control below is enforced in the core rather than in the thing that
asks.

| New surface | Exposure | Control |
|---|---|---|
| Outbound: app → user-configured LLM endpoint | A new egress path from the core itself, not through a plugin's network proxy | Base URL the user typed, nothing else; TLS; the API key lives in the vault; no telemetry; the audit log records operations, never payloads carrying secrets |
| Inbound: localhost listener for the MCP bridge | Any process running as the same user may try to drive the user's servers | 127.0.0.1-only ephemeral port; bearer token minted only by the settings UI, stored in a user-ACL'd file, compared in constant time; rotate and revoke in the UI; the bridge's handshake pins app version **and** protocol version and fails loudly on a mismatch; the master switch closes the listener |
| The model as an actor | Injection pivots to another server, or to a destructive action | One broker through which every AI-originated call passes; three confirmation modes enforced at the broker, never at a door; chat scope pins a panel to its own session; `allowNewConnections` off by default; in strict mode the **choice of target** is itself confirmed |
| Credential exposure | The model asks, and keys answer | By construction — see below |
| Policy weakening | An unlocked workstation flips strict → bypass | Moving to a weaker confirmation mode requires the master password, on the same code path as a weakened plugin trust setting, and answers a wrong password and a locked vault with one error |
| A door skipping the broker | Two doors, one trusted | The doors carry an origin tag (`chat` / `mcp`) used for scoping and audit only, and never as authorization of its own |

**AI never receives vault material.** This is not a redaction rule; it is the shape of the feature. A
model names sessions, paths and commands, and the core resolves credentials at the moment it dials,
exactly as [agent forwarding (ADR-022)](adr/022-agent-forwarding.md) lets a remote sshd sign with a
key the caller never exposes. No SSH private key, no password, no recovery key and no vault content
ever enters a prompt or a tool result, and `list_targets` / `session_state` return non-secret metadata
only. The AI API key is itself vault material and is held to the same standard as a connection secret:
it is **not** part of `AppSettings` (which crosses the bridge as a DTO), it is an additive optional
field in `VaultData` written through a dedicated write-only RPC, and `GetSettings` returns only a
masked hint — `set: true` and a four-character tail. It round-trips to the frontend no more than a
connection password does (see [Connection field secrets](#connection-field-secrets)).

A refusal is answered structurally, with the reason ("AI operations are disabled in settings"), so the
model can relay it without being handed internals — and is audit-logged, like every other policy
denial in this document.

**Failure postures** — what each broken precondition does, all of them deny rather than allow:

| Condition | Outcome |
|---|---|
| Master switch off | No AI UI, MCP listener closed, the broker refuses every call regardless of what the frontend claims. The frontend hides the controls; the broker does not depend on it having done so |
| Vault locked | Zero targets, `open` impossible, every call refused with a reason. Locking the vault removes the feature's reach, as it removes every session's |
| Application not running | The bridge exits non-zero and the harness is told "xQuakShell is not running". There is no store of credentials for a bridge to read offline |
| Guard model unreachable, or its verdict malformed | Manual confirmation. Never a pass, and never a silent retry |
| Confirmation unanswered | Timeout denies, and the MCP tool call fails with "user confirmation timed out". An absent user is not consent |
| An AI open of a host whose key is not in `known_hosts` | Refused before connecting, with "connect once manually first". Auto-trust is never available (CLAUDE.md §2.1), and an interactive host-key prompt with nobody at a keyboard is a stall, not a boundary |

The confirmation dialog names **which door asked**, because "Claude Code wants to run …" and "the chat
in server1 wants to run …" are different decisions, and an audit record that does not distinguish them
answers nothing afterwards. An arguments digest goes into the audit record; the user is shown the full
argument text, never the digest in its place.

Local files are fenced the way the host fences everything else: the model never chooses a free local
path. Uploads read only from a root the user already planted (the local file manager's current
directory for the chat door, the harness's working directory for the MCP door), downloads land in a
per-session staging directory under the app data directory, and every path is still checked against
escaping its root by the zone port that owns that filesystem ([ADR-007](adr/007-host-filesystem-trust.md)).

## API version handshake (ADR-012)

Plugin API compatibility is negotiated at `initialize`, not trusted from the static manifest. The host advertises its full API descriptor (envelope version + per-capability versions and feature flags) and re-checks the plugin's `requires` against the **live** registry, failing closed on any skew. The host is the sole authority: a plugin's echoed descriptor is never trusted for enforcement. Incompatibilities surface as `-32009` (version) / `-32010` (missing feature) and are logged.

## Ownership (IDOR)

Authorization for vault and session data is enforced in the **usecase** layer:

| Resource | Rule |
|----------|------|
| `vault.getConnection` / `vault.getSecret` | Allowed only when `SessionManager` has an active session where `pluginId` and `connectionId` match |
| `view.postMessage` (inbound) | Allowed only for `panelId` values contributed by the same plugin |
| `session.updateState` / `session.writeTerminal` | **Usecase:** `PluginSessionRPCHandler` + `PluginSessionAuthorizer` enforce scope and bound sessions; **Usecase:** `SessionManager` verifies `pluginId` owns the session |

### Terminal isolation policy

- Plugins with `capabilities.session.terminal: true` **must** use `isolation: per-session`. `allowMultiSession` is rejected for terminal plugins.
- Non-terminal plugins may set `allowMultiSession` only with `isolation: per-plugin` and explicit install-time user consent (`multiSessionAccessGranted` in vault settings).
- Install preview shows a **multi-session warning** when `allowMultiSession` is set; install is audit-logged.
- Every session bind/unbind is audit-logged (`session.bind` / `session.unbind`).
- **Per-session:** RPC target `sessionId` must match the process instance session.
- **Per-plugin:** RPC target `sessionId` must be in the host **bound session registry** (populated on `session.connect`, cleared on disconnect).
- Cross-plugin session IDOR is denied in `SessionManager`; cross-session IDOR within the same plugin is denied by scope rules above.

## UI asset sandbox

- Plugin WebView assets are served only from `<pluginRoot>/ui/` with extension allowlisting.
- Binary artifacts (`*.exe`, `plugin.json`, etc.) are not served over HTTP.

## Process resource limits

- **Linux:** `RLIMIT_DATA` and `RLIMIT_NOFILE` via `Prlimit` (128 MiB memory cap, same as the Windows Job Object). Not `RLIMIT_AS`: it caps virtual address space, and the Go runtime reserves multi-GiB arenas at startup while touching a few MiB, so an AS cap kills a Go plugin before `main()`. `RLIMIT_NPROC` is deliberately not set either — Linux accounts it per-UID, so any small cap fails the plugin's first `clone()` because of processes it does not own.
- **macOS / BSD:** `RLIMIT_AS`, `RLIMIT_NOFILE`, best-effort `RLIMIT_NPROC` via `Prlimit`.
- **Windows:** per-process Job Object with `PROCESS_MEMORY` / `JOB_MEMORY` caps (128 MiB) and kill-on-close.
- Exactly one goroutine calls `cmd.Wait()` per plugin child (`processReaper`).

## Secrets (ADR-002)

- Manifest declares allowed fields in `capabilities.vault.getSecret` (no wildcards).

- User must grant access at install time when the plugin requires secrets.

- Grants are stored in vault settings (`secretAccessGranted`).

- `passphrase` is returned only when the identity is encrypted **and** the host `PassphraseCache` holds the user-supplied value for that session.

- Secret values are never written to audit or plugin logs.
- Plugins should use structured `log.write` with a `fields` map. Sensitive field keys (`password`, `secret`, `token`, `key`, …) are stripped at the IPC boundary.
- Free-text `message` values still pass through heuristic redaction as a fallback.

## Process isolation (ADR-003)

- Default: **one process per plugin ID** (`per-plugin`).
- Optional: **one process per session** (`per-session` in manifest).
- Per-session processes receive a **session-scoped `dataDir`**; the FS capability proxy uses the same directory as `initialize.dataDir` (no cross-session file access).
- Windows: child processes are assigned to a Job Object with kill-on-close (startup fails if job object unavailable).
- Linux: `PR_SET_PDEATHSIG`, dedicated process group (`Setpgid`), and tracked PIDs killed on host shutdown.
- Crash recovery: supervisor restarts with exponential backoff (max 3 attempts), sends `activate`, then re-sends `session.connect` while sessions remain active.
- `engine.args` is rejected in v1 to prevent manifest injection.

## Graceful shutdown
1. Core sends `deactivate` as a **notification** (plugins: `RegisterNotification` / `OnDeactivate`).
2. Core sends `shutdown` as an **RPC request** with a short timeout (plugins: `Register` / `OnShutdown`, return `{"ok":true}`).
3. Core closes plugin stdin; if the process has not exited within the grace period, it is force-killed.

## Activation policy
Plugins start only via declared `activationEvents`:

| Event | Meaning |
|-------|---------|
| `onStartup` | Start when the host starts |
| `onProtocol:<id>` | Start when a connection uses that protocol |
| `onCommand:<id>` | Start when a contributed command runs |
| `onManual` | Start via **Settings → Start plugin** (`StartPluginManual`) |
| `onView:<panelId>` or `onView:*` | Start when a contributed WebView panel is opened |

`PingPlugin` does not auto-start. Disabled plugins are stored in vault settings (`plugins.disabled`) and cannot start until re-enabled.

## WebView sandbox

Plugin UI loads in a sandboxed iframe (`allow-scripts` only). CSP on asset responses allows `script-src 'self'`.

Host↔iframe `postMessage` uses an explicit target origin:

- The host appends `?hostOrigin=<host origin>` to the iframe URL.
- The host sends messages to `*` because the sandboxed iframe has an opaque origin; delivery is scoped to `iframe.contentWindow`.
- Plugin scripts reply to the `hostOrigin` query parameter and ignore messages from other origins.

## Event bus

- Publish: namespace `plugin.<ownId>.*` enforced at manifest validation **and** runtime; `core.*` publish is rejected.
- Subscribe: allowlist — `core.session.*` or explicit `core.session.opened|closed|stateChanged`; broad `core.*` rejected at manifest validation.
- Session events delivered only to plugins with active sessions.
- Rate limit: 100 events/second per plugin.
- Inbound plugin RPC resets the idle-suspend activity timer.

## Channel bus (ADR-011)

Full wire format, `channel.open`/`channel.close`, credit model, and purpose semantics: [plugin-api.md — Channel bus](./plugin-api.md#channel-bus).

- **`exec` requires explicit install-time user consent**, exactly like `auth.provider` and `allowArbitraryOutbound` — running arbitrary commands over the user's already-authenticated session is high-impact and must never be silently grantable. The install preview shows a dedicated consent line ("Run commands over your authenticated session (exec channel)") whenever the manifest declares `exec` in `capabilities.channel.purposes`. `embed-stream` and `tcp-relay`/`udp-relay` require no new consent beyond the existing ADR-008 embed consent and the existing `allowArbitraryOutbound`/`allowPrivateNetworks` network model, respectively.
- **`exec` commands are argv-array allowlists, never shell strings** — see [plugin-manifest.md — `exec` command allowlist](./plugin-manifest.md#capabilities) for the template/regex schema. The host always invokes via an argv array, eliminating command injection as a class of bug rather than relying on escaping.
- **IDOR ownership carries over unchanged:** a channel's `parentSessionId` is checked against the same session-binding/ownership rule that already protects `vault.getSecret` and the tunnel proxies (see [Ownership (IDOR)](#ownership-idor) above) — a plugin may open or hold a channel for a session only while it owns an active binding for it.
- **`tcp-relay`/`udp-relay` audit the canonicalized, post-validation target, never the raw plugin-supplied `hint`** — the same principle already applied to dial-policy audit entries under [Network outbound (SSRF)](#network-outbound-ssrf) below: logging the raw value would let two different encodings of the same address (DNS name vs. IP literal vs. non-canonical IP form) look like different events, or let a bypass attempt look benign in the log.
- **`hint` validation reuses the existing dial policy verbatim** — `tcp-relay` and `udp-relay` are checked through the same allowlist/IP-restriction functions `net.dial` already uses (`tcp:host:port` and `udp:host:port` respectively), not a parallel validator.

## Discovery subtrees (ADR-014)

Full node model, the three `discovery.*` verbs, and limits: [plugin-api.md — Discovery subtrees](./plugin-api.md#discovery-subtrees).

- **`discovery.publish` is gated** by the same capability `Gate` that denies undeclared methods with `-32001` and audit-logs the denial. `discovery.observe`/`discovery.invokeAction` go host → plugin and never reach the gate — the host simply never addresses them to a plugin lacking the `discovery` capability or whose `parentProtocols` doesn't match the connection's protocol.
- **IDOR ownership carries over unchanged:** `discovery.publish` is accepted only for a session the plugin holds an active binding for — the same rule that protects `vault.getSecret`, the tunnel proxies, and the channel bus (see [Ownership (IDOR)](#ownership-idor) above).
- **`discovery.invokeAction` is audit-logged** with the full list of target `nodeIds`, including mass actions.
- **Host/plugin field separation is enforced, not advisory:** the host never writes to a node's `Status`, and `Branch` fields (`State`, `Truncated`) sent by a plugin in a `discovery.publish` snapshot are **silently ignored** — the publish itself is still accepted and processed. This is not treated as a protocol violation or an attack: a plugin sending `Branch.State`/`Truncated` is ordinary author carelessness (`Branch` is host-computed and never belongs in a plugin payload), and rejecting the whole snapshot over one stray field would be disproportionate — the host would rather drop the field and keep the children the plugin actually reported.
- **XSS:** discovery icons render exclusively as `<img src="data:image/svg+xml;base64,…">`, never inlined — inline SVG insertion would execute scripts from the plugin's bundle inside the main window. An unknown `iconId` at publish time degrades to no icon (logged), not a rejected publish.
- **Spoofing:** `Label`/`Tooltip` are stripped of control characters and Unicode bidirectional overrides (U+202A–U+202E, U+2066–U+2069) before render, so a discovered resource's name cannot visually spoof a neighboring tree row.
- **No new process privilege:** discovery carries metadata only; the actual work (enumeration, exec) rides the already-gated `channel`/`exec` capability, which already carries its own install-time consent. Discovery itself needs no separate consent gate beyond one `PermissionSummary` line.

## Network outbound (SSRF)
Full `net.*` RPC reference and limits: [plugin-api.md — Network API](./plugin-api.md#network-api).

- **Allowlist mode (default):** manifest `outbound` patterns are validated (`tcp:host:port` only; no wildcards). Host resolves the target before dial; loopback, RFC1918, link-local, and metadata IPs are blocked unless the manifest explicitly allowlists that IP literal. Dial uses the resolved IP address to prevent DNS rebinding between policy check and connect.
- **Arbitrary outbound mode:** when `allowArbitraryOutbound: true`, plugins may dial any resolvable public host on TCP ports 1–65535 after install-time user consent (persisted in vault settings). Private/LAN/loopback addresses remain blocked unless `allowPrivateNetworks: true`. Combined allowlist + arbitrary: a dial succeeds if either mode permits the target.
- Install consent for arbitrary network access is audit-logged alongside other elevated permissions.

## Terminal backpressure

Plugin terminal output is written to a bounded channel. If the UI consumer does not read within **2 seconds**, the host returns `ErrTerminalBackpressure` instead of silently dropping bytes.

## IPC limits

- Maximum NDJSON frame size: **256 KiB**
- Maximum single `fs.read` / `fs.write` chunk: **256 KiB**
- Maximum sandboxed file size (via chunked I/O): **16 MiB**
- FS paths must use `${pluginData}` prefix; resolved roots must stay under plugin install directory.
- Symlinks rejected on FS access.

## Install security

- Zip-slip protected bundle extract (`pathsafe.UnderRoot`).
- Bundled and user-installed plugins validate `SHA256SUMS` when present; hash mismatches hard-reject the plugin. Signed plugins require `SHA256SUMS` — the manifest signature binds to the checksum file digest so tampering a binary and recalculating checksums alone cannot pass verification.
- Protocol ID conflicts rejected at discovery.

## Portable data layout (ADR-006)

All writable plugin and vault storage lives under `<exeDir>/data/`.
**ADR-006 exception:** read-only bundled plugins may ship in `<exeDir>/plugins/` next to the executable (no writes required). This is a deliberate fallback for portable/USB distributions that ship reference plugins without pre-populating `data/plugins/`.

Plugin discovery scans, in order:

1. `<dataRoot>/plugins` (user-installed; writable portable state)
2. `<exeDir>/plugins` (bundled read-only fallback)

User-installed plugins **override** bundled plugins with the same manifest `id`.

## Host trust boundary (ADR-007)

The host application (Wails UI) operates on the user's filesystem **without a sandbox root** via `domain.HostFileSystem`. This is intentional: an SSH client must list, transfer, and open files anywhere the user can access.

| Caller | FS access | Path-jailed |
|--------|-----------|-------------|
| Host UI (Local Files, transfers, dialogs) | `HostFileSystem` | No |
| Portable internal state (temp, layout) | `PortableDataStore` | Yes (`<exe>/data`) |
| Plugin `fs.*` IPC | `FSProxy` | Yes (manifest `${pluginData}`) |

Plugins **cannot** invoke Wails host methods or `HostFileSystem`. Their only filesystem surface
*through the host* is manifest-gated IPC. The jail in the last row is a property of that RPC
surface, not of the plugin process, which reaches the filesystem directly with the user's token —
see [Trust model](#trust-model-and-what-it-does-not-cover).

See [adr/007-host-filesystem-trust.md](adr/007-host-filesystem-trust.md).

## Session embed surfaces (ADR-008)

Embed sessions serve plugin `ui/` assets and WebSocket tunnels through a **core-hosted broker** at `/embed/s/{token}/…` (same origin as the Wails app). Plugins do not bind listening HTTP ports by default.

| Threat | Mitigation |
|--------|------------|
| IDOR (another session's embed) | 256-bit token bound to `sessionId`; revoked on close/crash |
| Token guessing | Rate-limit failed `/embed/` lookups |
| Path traversal in UI assets | Token lookup → plugin `ui/` root only; `pathsafe` checks |
| XSS in plugin UI | CSP on embed routes; sandbox `allow-scripts allow-same-origin` |
| Arbitrary external iframe URLs | Host rejects; only registered descriptors |
| Secret in URL | Forbidden; tokens are path segments, not query params with secrets |
| WS hijacking | Token required at tunnel upgrade |
| Memory exhaustion | 64 KiB max frame; 32 MiB/s default bandwidth; inactive tab backpressure |

Mode B (`localEmbedServer`), which let a plugin bind its own loopback HTTP port, has been removed
from the `session` capability. The broker above is the only embed path, so a plugin process opens no
listening socket at all — a precondition for the OS-level isolation work. See
[adr/008-session-embed-surfaces.md](adr/008-session-embed-surfaces.md).

Tunnel payload bytes are **not** audit-logged. Control events (`session.embed.register`, `session.embed.revoke`, auth failures) may be logged without secrets.

## Plugin UI surfaces (ADR-015)

The `ui` capability lets a plugin draw its own tabs, modal dialogs and the property panel of a
discovery node. It grants **no new access to the remote machine**: every byte a surface displays
was already obtainable through `channel`/`exec`, which carries its own install-time consent. What
`ui` governs is where those bytes may be drawn, which is why it needs no consent prompt of its own
— the same argument ADR-014 made for `discovery`.

- **Capability gate.** `surface.*` requires a non-empty `ui.surfaces`; `dialog.*` requires
  `ui.dialogs`; `discovery.publishDetails` requires `discovery` **and** `ui.nodeDetails`. A denial
  is `-32001` and is audit-logged, like every other gated method.
- **IDOR.** `surface.open` names a `parentSessionId` and is accepted only for a session the plugin
  holds an active binding for — the rule that already protects `vault.getSecret`, `channel.open`
  and `discovery.publish`, on the same code path. Every later `surface.*` call names a `surfaceId`,
  and one owned by another plugin returns the same error as one that never existed, so ids cannot
  be probed. Dialogs follow the same rule for `dialogId`.
- **Audit.** `surface.open`, dialog submit and `discovery.applyDetails` are audit-logged with the
  plugin, session and node they name. Writes are not: they are a stream, and burying the entries
  that describe a claim under the ones that describe traffic helps nobody reading afterwards. Two
  things are deliberately absent from the lines: the plugin-authored surface title, and a dialog's
  submitted **values** — a form field holds whatever the user typed into it. Which fields were
  answered is recorded; what was answered is not.
- **No markup from a plugin, ever.** Titles, labels, field values and `code` contents are rendered
  as text; icons remain `<img src="data:...">`. Nothing a plugin sends is interpolated as HTML.
- **Sanitization.** Every plugin-authored string that is drawn is stripped of control characters
  and Unicode bidirectional overrides (U+202A–U+202E, U+2066–U+2069): surface and dialog titles,
  field labels, descriptions, placeholders, select option labels, a surface's error message and a
  dialog's per-field errors. A title cannot spoof the tab beside it, and a label cannot reorder the
  sentence above the button being pressed. Two exemptions, both deliberate: a `select` option's
  **value** is data the plugin matches a submit against rather than something drawn, and a `code`
  field's content keeps its control characters because tabs and newlines are what makes it readable
  — bidirectional overrides stay refused there. `keyValue` entries are **refused** rather than
  stripped: the value travels onward as data, and silently altering data is worse than refusing it.
- **No secrets in dialogs.** A `secret: true` field is refused in a dialog or a details panel. A
  secret's storage story is the vault, keyed by connection and field id; a dialog has neither, so a
  secret field would be a plaintext string wearing a lock icon. Plugins needing one still go
  through `vault.getSecret` under its existing consent.
- **The host stores no node details.** `applyDetails` hands values to the plugin, which persists
  them in `${pluginData}`. The core cannot name a discovered resource stably across restarts, and a
  plugin's opinion about a remote object is not core state.
- **Lifetime.** A surface never outlives the session whose authorization it borrowed: session close
  tears down its surfaces after the channels that feed them and before the SSH client. A plugin
  process exiting takes its own surfaces and dialogs with it, and each surface's output queue and
  the goroutine draining it end with it.
- **Rate limits.** `discovery.publishDetails` is metered on the `discovery.publish` budget, shared
  rather than duplicated: a push costs the host a round trip back to the plugin when the panel
  re-reads, so an unmetered one would be an amplifier. `surface.write` is bounded by a per-surface
  output queue and answers `-32003` when it stays full.

## Local terminal (ADR-020)

A local terminal is a shell on the user's own machine, opened from the connections-tree toolbar or a
hotkey. It sits outside the plugin boundary entirely, and that is the security property worth
stating: a plugin is confined by an AppContainer or a Landlock ruleset precisely so it cannot run
arbitrary code, and a plugin able to ask the host for a shell would walk around all of it.

- **No capability, no host method, no API surface.** Nothing in `pluginApi` opens a local shell, and
  nothing in the capability registry grants one. There is no gated version of this to consent to.
- **The opening RPC takes no arguments and never will.** `AppAPI.OpenLocalTerminal()` is niladic, so
  nothing the frontend sends can influence which program runs. The shell comes from the catalog the
  backend discovered, selected by a settings key the backend validates against that closed set — a
  stored value naming an uninstalled or unknown shell resolves to the platform default rather than
  being executed as a path. This is what makes the command-injection question have no surface to
  attach to, rather than an escaped one.
- **Enforced by tests, not by convention.**
  [`test/unit/architecture/local_terminal_isolation_test.go`](../test/unit/architecture/local_terminal_isolation_test.go)
  carries two checks: an import of the local terminal added to a plugin package fails the first, and
  an import of a plugin package added to `localshell` fails the second.
- **Keystrokes are not recorded.** The audit log gets one entry saying a shell was opened and which
  one. An SSH session logs submitted commands because that trail is about somebody else's machine;
  this is the user's own computer, where a shell history already exists. Recording it would put the
  user's local keystrokes into a file that exists to answer for remote actions.
- **It holds nothing from the vault**, so locking the vault hides it rather than killing it.

## State sync (ADR-023)

Sync carries a vault between the user's devices, and into team vaults shared with other accounts,
through a self-hosted server, `xqsyncd` ([admin guide](sync-server.md)). The design treats the
server as an adversary: it stores what it is given and decides nothing about it.

### What each party can do

| Adversary | Cannot | Can, by design or residual |
|---|---|---|
| Network attacker | Read, modify or replay traffic; downgrade the protocol or the crypto suite. TLS is pinned to the server's identity key, confirmed by fingerprint on first connection, and the `hello` offer is bound into the login | Block traffic |
| The server, its operator or a thief of its database | Read any field of any record (end-to-end encryption, padded sizes); forge or alter a record (every record is signed by a device the account's signed device log certifies); roll back or hide a record undetected (hash-chained heads and a Merkle root over each vault); add a device or a team member silently; guess a password offline from the database alone (OPAQUE; the server key file is kept outside the database and, on Windows, sealed with DPAPI) | Withhold data; show two devices different histories, which each detects on seeing the other branch (fork consistency, not prevention); see the metadata listed in the admin guide |
| A stolen, powered-off device | Anything but by guessing the local master password, which must be at least 12 characters once sync is on | — |
| A device running malware while unlocked | Weaken another device: a change that lowers a security setting, replaces a known host key or peer trust anchor, or clears `NonExportable` waits on each receiving device for that device's master password, or is refused outright; push a plugin binary (plugins sync by reference and install only through the normal, consented pipeline); survive revocation | Read what that device reads |
| A removed team member or revoked device | Read anything written after the removal: the vault moves to a new epoch whose keys it never receives | Keep what it read before |
| A team member with write access | Change membership without the admin role; pass an edit off as someone else's; touch anyone's personal vault; plant host keys for others (team vaults refuse that record type); silently redirect another member's credentials — changing a shared connection's address suspends every other member's credential binding to it until that member confirms | Edit what its role allows |
| A plugin | Reach the sync engine: no capability maps to it | — |
| A password guesser | Lock an account out: online attempts back off per account and address without locking | Guess online, slowly |

### What sync applies, and where it stops

- **Held changes.** A change from another device that would weaken this device's security settings
  (plugin trust, lockout, agent forwarding) or replace a known host key or a peer-trust anchor is
  quarantined until the user confirms it with this device's master password. A trash restore that
  would do the same is refused. A credential field edited on two devices becomes a conflict the user
  resolves; it is never settled silently.
- **Plugins by reference.** A plugin installed on one device is *offered* on the others. Installing
  the offer runs the normal pipeline — mandatory checksum, signature against the trusted publisher
  keys, the consent screen — and compares the staged build's `plugin.json` and `SHA256SUMS` digests
  with the recorded ones *before anything is written*; a release replaced behind the same tag is
  refused unless the user accepts it as a new version. A plugin uninstalled elsewhere is disabled
  here and uninstall is offered, never performed.
- **Plugin data.** Only files the plugin's manifest declares in `sync.paths` sync, never `tmp/`,
  never a link or a non-regular file, at most 8 MiB a file sent (16 MiB accepted from an older build)
  and 64 MiB / 4096 files a plugin. Paths
  from another device are checked when the record arrives (relative, no `..`, no drive letter, no
  alternate data stream, no executable mode, matching digest) and again by the jailed zone that
  writes them, which refuses to pass through a symlink or junction. Files are written only while no
  process of the plugin is running. Plugin data from another device remains untrusted input to the
  plugin.

### Deleting, and what "deleted" means

Deleted items stay in the trash for the vault's retention window (30 days by default). After that
they are purged from the server, and once the encryption epochs that covered them retire — at most
1.5 windows after the purge, at once after **Shred now** — no key that opens them exists on any
device or the server. What remains:

- **R1.** A server backup taken before a purge still holds the data, readable with the sync password
  valid at the time. `xqsyncd admin backup` deletes backups older than the trash window by default;
  changing the sync password after Shred now makes even a retained backup unopenable.
- **R2.** On a device, earlier writes of the local vault file may survive on an SSD, and
  `vault.age.vN.bak` upgrade backups are never deleted automatically. Use full-disk encryption.
- **R3.** What a removed member or a compromised device already read is theirs.
- **R4.** Whoever knows the sync password and can reach the server owns the account. Every new
  device is announced on all the others ("New device … Not you?"), and removing one replaces the
  account keys.

### Not covered

Malware on an unlocked device reading process memory; coercion; traffic analysis by timing; a
server that keeps two devices on different histories forever and never lets them meet (detected
the moment they do); a quantum adversary forging signatures in real time (record keys are already
encapsulated with hybrid ML-KEM, so recorded traffic does not become readable later).
