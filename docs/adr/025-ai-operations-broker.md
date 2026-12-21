# ADR-025: AI Operations — One Broker, Two Doors

## Status

Accepted. Adds one optional vault field; the vault schema does not move
([ADR-017](017-release-and-compatibility-policy.md)). Adds no plugin API surface, so no frozen
contract moves either — the later phase that makes *plugin* sessions AI targets needs its own record
for exactly that reason (see *What this does not cover*).

Design source: `docs/superpowers/specs/2026-12-07-ai-integration-design.md` — a working design
document, deliberately kept out of git, so it is named rather than linked: a reader without that file
in their tree has this record, which is meant to stand on its own. Its §4 (threat model) and §6.2 (the
ops broker) are normative for the code; this record states the decision and its reasons, and quotes
those two sections only where their exact wording is what the code implements.

## Context

The feature has two entry points, and they are not variants of one thing:

- **A chat panel inside the session window**, talking to an OpenAI-compatible or
  Anthropic-compatible endpoint the user configured in Settings.
- **An external harness** — Claude Code or any other MCP client — which reaches the *running*
  xQuakShell over MCP after the user says "deploy to server1" in someone else's terminal.

Both want the same thing: to act on the user's real, already-authenticated sessions.

The threat that shapes everything here is not a malicious model chosen at install time. It is the
input it is fed. Design §4, quoted because it is the reason the rest of this record is shaped the way
it is:

> **Principal added**: a remote LLM, driven by text that includes output of the very machines it is
> allowed to touch (prompt injection through remote logs, file contents, command responses is the
> primary attack, not a hypothetical).

So the actor to defend against is a remote program whose instructions arrive partly *from the servers
it is being asked to operate*. A hostile `README` on a compromised host can address the model
directly. Anything the design can express as "the model does not hold the capability" it should, and
anything it must express as "the model asks and a policy decides" has to decide without trusting the
requester.

The precedent that makes the whole feature coherent is [ADR-022](022-agent-forwarding.md): a remote
sshd signs with vault keys it never sees, because the host answers on its behalf. An AI agent naming
operations is the same posture one layer up — it names what to do, the core does it with credentials
that never leave the process holding them.

Two facts about the codebase constrain the shape. `internal/usecase` may not do HTTP or import
third-party packages, so the model client and the MCP wire protocol are necessarily `infra` behind
domain ports. And ADR-024 went out of its way to open **no** listener at all for detached windows, so
the localhost socket this feature needs is a deliberate reversal that has to be paid for.

## Decision

**1. One broker; the doors are thin.** A single `usecase` service owns targets, tools, policy and
audit. The chat panel is a Wails client of it; the MCP server is a transport adapter over the same
service, on the `internal/syncserver` pattern (usecase core, infra adapters). There is no second,
weaker path to a session behind a `sessionId` — the argument ADR-015 makes for surfaces applies
unchanged here.

The two doors carry an `origin` tag (`chat` | `mcp`). It is used for **scoping and audit only**. No
authorization decision is made on the basis of which door asked, because a door that could be
trusted to be the other door would be the bypass.

**2. The master switch is enforced where the frontend cannot reach it.** With `AI.Enabled` false there
is no AI UI, the MCP listener is closed, and the broker refuses every call. The frontend hides the
controls and the broker independently refuses; a compromised or simply buggy frontend cannot get one
operation through while the setting is off. One of those two is decoration. The other is the gate.

**3. Three confirmation modes, enforced at the broker, never at a door.** `strict` (default) puts
every write-class action in front of the user in an app dialog naming the tool, the full argument
text, the target and **which door asked** — "Claude Code wants to run …" and "chat in server1 wants
to run …" are different decisions and must read differently. `guard` asks a second model for an
allow/deny/manual verdict. `bypass` executes, still audited. The pipeline every call runs, verbatim
from design §6.2:

```
master Enabled? → vault unlocked? → origin scope → target class policy:
  read  → execute
  write → ConfirmationMode:
            strict → in-app confirm dialog: full tool name, full args text,
                     target, origin (the AgentConfirmQuestion precedent); an
                     args digest goes into the audit record, never in front of
                     the user in place of the text
            guard  → guard model verdict; allow|deny|manual; fail-closed → manual
            bypass → execute (audited)
→ execute via existing services (IDOR rules there are NOT re-implemented)
→ audit record: origin, tool, sessionID/connectionID, class, policy verdict
```

The `AgentConfirmQuestion` precedent is load-bearing, not decorative: it is the existing shape of "a
usecase asks the presentation layer to put a decision in front of the user and waits for an answer",
with a timeout that becomes a deny. An MCP tool call simply blocks on the same dialog — MCP tolerates
long-running calls, and there is no other place a decision could be shown, because the harness that
asked is not the thing the user is looking at.

**4. Weakening the confirmation policy costs the master password.** Moving to a weaker
`ConfirmationMode`, or enabling `bypass`, requires re-authentication, reusing the
`SavePluginSettings` pattern: `PluginTrustWeakened` detects the downgrade, `VerifyMasterPassword`
checks it, and the outcome is one error (`ErrPluginTrustReauthRequired`) whether the password was
wrong or the vault is locked, because two distinct answers would make this endpoint a master-password
oracle. Without this, the "attacker with an unlocked workstation" row of the threat model is a
one-setting walk from injection to unconfirmed `exec`.

**5. Scope is a property of the door, not of the request.** A chat panel's broker binding is minted
per `SessionView`; with `ChatScope = currentSession` (the default) a request naming any other session
is refused as an IDOR violation, on the same reasoning that already refuses another session's embed
token or another plugin's `sessionId`. The MCP door's scope is every open session, plus connections
when `AllowNewConnections` is on. Injection that persuades a panel on `server1` to reach `server2`
fails at the binding, before any policy mode is consulted.

**6. Opening new connections is off by default, and the target itself is confirmed.**
`AllowNewConnections` defaults to false. Even with it on, `open_session` is a gated call, and in
strict mode the *choice of target* is what gets confirmed, not only the fact that something connected
— the pivot an injection wants is a new target, and confirming the command that runs after the
connection exists would confirm the wrong thing.

**7. An AI-originated connect requires an already-known host key.** Design §6.2, which the broker
implements literally:

> an AI-originated open is refused with a structured reason when the connection's host key is not yet
> in `known_hosts` ("connect once manually first"). §2.1 p.4 forbids auto-trust, and parking an
> interactive host-key decision blind for an absent MCP user is not a boundary, it is a 10-minute
> wait.

Both halves matter. Auto-trust is out. And an interactive host-key prompt with nobody at the keyboard
is not a security boundary — it is a stall that ends in whatever the timeout does, so the decision
belongs to the human who is at a keyboard, in a normal SSH session, before an agent is allowed to use
it. Confirming a *target choice* and deciding to *trust a host key* stay two different dialogs with
two different audit records: collapsing them would let a target confirmation double as host
verification, which is the exact substitution strict host-key checking exists to prevent.

**8. The model never chooses a free local path.** Uploads read only from a root the user already
planted — the local file manager's current directory for the chat door, the bridge's working
directory (the harness's project folder) for the MCP door. Downloads land in a per-session staging
directory under the app data directory, which the chat panel offers to reveal. Both tools are
write-class for policy, and every local path is still checked against escaping its root by the zone
port that owns that filesystem (ADR-007), not by a check bolted onto the tool. The staging directory
is a separate directory per session so that a download started against one session cannot be read
back through another's tools.

**9. `exec` gets a new ctx-aware variant beside the existing one, not a patched version of it.**
`SessionIOService.Exec(sessionID, cmd string) (string, error)` carries no context, no timeout and no
output bound, and answers a non-zero exit with `("", err)` — acceptable for a human watching a
terminal, fatal for an agent, for which a failing command is the ordinary case whose output it needs.
The broker's variant returns output, exit code and an explicit truncation flag under a 256 KiB bound,
the same cap the plugin frame already uses. The existing method is left alone: callers that render a
terminal should not change behaviour because an agent needed structured results.

Every tool otherwise runs over the existing services (`domain.RemoteFS`, the transfers pipeline, the
session registry, the lifecycle service), and their IDOR rules are **not** re-implemented at the
broker. A second copy of an ownership check is a second place to get it wrong.

**10. The API key is vault material, and the model never sees it.** The key is deliberately not a
field of `AppSettings`, because `AppSettings` crosses the bridge as `AppSettingsDTO` and anything in
it round-trips to the frontend. It is stored as an additive optional field in `VaultData` — encrypted
at rest with the rest of the vault, exactly like `pluginSecrets` — written through a dedicated
write-only RPC, and `GetSettings` returns only a masked hint (`set: true`, a four-character tail).

This does **not** bump `CurrentVaultVersion`, and the precedent is checked rather than asserted:
`VaultData.PluginSecrets` is an additive `omitempty` map added without touching the version, and the
comment above `PeerTrust` in `internal/domain/vault_data.go` records that `Passwords` and
`PluginSecrets` were added the same way. `test/unit/release/schema_version_test.go` is the gate that
the shape held.

More generally: **AI never receives vault material** — not the API key, not SSH keys, not passwords.
`list_targets` and `session_state` expose non-secret metadata only. This is the ADR-022 posture, and
the statement belongs in [the security model](../security-model.md#ai-operations-adr-025), not only
here.

**11. The MCP door is unreachable without a token only the settings UI can mint.** A 127.0.0.1-only
ephemeral TCP port; a bearer token stored in a file under the app data directory with user-only ACL
and compared in constant time; rotate and revoke from the UI; the listener bound to the lifetime of
`Enabled && MCP-enabled` and to shutdown. The bridge is a **separate binary**, `cmd/xqmcpbridge`, and
its handshake pins both `AppVersion` and the internal protocol version — a mismatch is a hard,
human-readable failure rather than silent skew between two builds of the same feature.

The token, not the loopback address, is the boundary: a process running as the same user can open a
socket to any port, so "localhost only" bounds *who can try*, not *who succeeds*. That is why the
token file's ACL and the settings-UI-only minting are part of the decision rather than details of it.

**12. Nothing is added to the model's context that the servers wrote.** v1 puts no terminal scrollback
in the prompt: the model reads the server through tools, on a broker's terms, rather than receiving a
dump of bytes a hostile host produced, unfiltered, as instructions. The guard model sees a tool+args
digest, the target identity and the last user intent line — not the transcript and not vault data,
because a second model judging an action needs the action, not whatever convinced the first one.

## Approaches considered

- **A. Broker in `usecase`, two thin doors** — chosen. One policy, one audit trail, and the chat door
  keeps the streaming and progress events the in-app experience needs.
- **B. Reuse the plugin machinery** (a first-party plugin plus capability proxies) — rejected on
  facts, not taste: a plugin cannot listen on a socket (ADR-018 makes network capability
  outbound-only through the host proxy), and plugin UI is confined to terminal/log/dialog surfaces
  (ADR-015). Neither door is expressible without growing the core anyway, and growing the core behind
  a plugin boundary buys a sandbox this actor does not need and a capability surface nobody asked for.
- **C. MCP server as the single source of truth, the in-app chat as its internal client** — rejected:
  token streaming, transfer progress and confirmation round-trips are all richer than MCP's
  request/response tool-call shape, so each would need a second channel next to the protocol. The
  indirection buys an equality of doors the shared broker already gives for free.

## Consequences

- A new egress path from the core, to a base URL only the user typed, over TLS, with no telemetry.
- The first inbound network listener xQuakShell offers to another local process. ADR-024 concluded
  that opening no listener at all was worth a second process; this one opens a listener because the
  feature's whole point is to be reachable from a process we did not start, and pays for it with the
  token, the ACL'd token file, the version-pinned handshake and the master switch.
- The MCP wire protocol lives in `infra` (or the bridge), never in `usecase` — `internal/usecase` may
  not import `github.com/*`, and that restriction is machine-enforced, so the split is not a style
  choice. `usecase/ai_mcp.go` holds only tool-schema-to-broker-call mapping in stdlib types.
- Confirmation is a blocking wait for an MCP caller, and an unanswered confirmation is a **deny**
  after a timeout, never a pass. A harness whose user walked away gets a failed tool call, not an
  executed one.
- The chat panel is decomposed from the first commit: a session-window column toggling between the
  file browser and a chat transcript accumulates transcript, composer, tool-call rows and event
  wiring faster than the Svelte script budget (200 code lines) allows.
- Nothing here touches a frozen contract: `pluginApi`, the capability set, the manifest schema,
  `bundleFormat` and the on-disk schemas are unchanged.

## Residual risk

Named because a risk that lives only in a commit message stops being a risk in anyone's mind:

- **Injection that asks for something legitimate.** Confirmation of the full argument text is the
  defence, and it rests on the user reading it. `bypass` is a user setting whose entire residual is
  this; it is reachable only with the master password, and the person who can type the master password
  already owns the vault.
- **Read tools are unconfirmed in every mode.** Reading a file is where injection pays first, and
  making reads confirm would make the feature useless. The bounds are the chat scope, the ADR-007 path
  checks on the remote and local filesystems, and the 256 KiB output cap.
- **A same-user process against the MCP port.** It can try; success requires the token from a file that
  process's own user can read. Against malware running as the user, this feature is one more thing it
  can drive, and no setting here fixes that — the same-user boundary is the one the whole application
  already rests on.
- **Guard mode's verdict quality is unknown.** It fails closed to manual confirmation on an
  unreachable guard or a malformed verdict, so its worst case is the strict dialog, not a pass.

## What this does not cover

- **Plugin sessions** (RDP and future protocols) as AI targets. That needs a new capability feature
  on `session`, a new consent prompt and a new abuse surface — a plugin answering commands *it* dials —
  and therefore its own ADR and a CHANGELOG `Compatibility` entry. Graphical-only plugin sessions are
  not targets at all in v1 beyond read-only state.
- **Terminal scrollback as prompt context**, deferred by decision, as an injection surface.
- **Conversation persistence.** Chat memory is in-process, per panel, and is not synced or written to
  the vault.
- **Cost metering, model catalog browsing, multi-vault retention changes.**

## Tests

The policy matrix × origin × lock state is pure `usecase` logic over fake session services — no model,
no network. The edges that must go red when the guard is deleted, each a mutation target:

- master off refuses, with a UI that claimed otherwise; vault locked refuses with a reason;
- `ChatScope = currentSession` refuses another session; `AllowNewConnections` false refuses `open_session`;
- an unknown host key refuses an AI open, and the refusal is a structured reason, not a host-key prompt;
- strict with no answer denies on timeout; a guard call that errors or answers garbage yields manual;
- weakening the confirmation mode without the master password fails, and yields one error shape for a
  wrong password and a locked vault;
- the API key never appears in `AppSettingsDTO`, and the masked hint is all `GetSettings` returns;
- the bridge refuses a handshake whose app or protocol version differs.
