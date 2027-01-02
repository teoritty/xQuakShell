# Changelog

Notable changes to xQuakShell. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and the project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

**Every release carries a `Compatibility` block and a `BREAKING` section.** `BREAKING` is present
even when there is nothing to report, so its absence always means the entry is incomplete rather
than that the release was safe. The compatibility numbers are separate axes and move independently
of the application version — see [ADR-017](docs/adr/017-release-and-compatibility-policy.md).

The newest versioned heading is the release being prepared. Only the latest release is supported;
fixes, including security fixes, ship in a new release rather than as patches to an older one
(see [SECURITY.md](SECURITY.md)).

## [1.6.0]

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 (unchanged) |
| Capabilities | all 1.0.0, unchanged |
| Manifest schema | unchanged |
| `bundleFormat` | 1.0.0 (unchanged) |
| Vault schema | 5 (unchanged) |
| Vault envelope | 2 (was 1; see BREAKING) |
| Audit schema | 1 (unchanged) |
| `syncProtocol` | 1.0.0 (unchanged) |
| Sync crypto suite | 1 (unchanged) |
| Sync record schemas | 1 for every record type (unchanged) |
| Sync state schema (`data/sync/state.db`) | 1 (unchanged) |
| Server store schema (`xqsyncd.db`) | 2 (unchanged) |

### BREAKING

**The vault envelope moved from 1 to 2: the vault key is now an age hybrid (post-quantum)
identity.** A vault whose only credential is the master password is rewritten the first time this
release unlocks it, after a byte copy of the previous file is saved as `vault.age.envelope-v1.bak`;
an earlier release can no longer open the rewritten file, and rolling the application back means
restoring that copy. Vaults that also hold a recovery key are deliberately left unrewritten until
the master password and recovery key are rotated together (change master password, or a recovery
reset) - no credential stops working that the user did not rotate. Old vault files stay readable
by this release either way.

### Added

**AMOLED theme.** Settings → Appearance now offers a second palette alongside Dark. AMOLED
paints windows and panels true `#000000`: on an OLED screen those pixels switch off, and
that is the whole point — the charcoal of the Dark theme is a compromise that an OLED panel
does not need. Surface levels there are separated by small luminance steps rather than
greys, text carries a slight warm tint, and the error colour steps up so it stays as
readable on pure black as it was on charcoal. There the accent is monochrome: buttons,
checkmarks and focus rings turn warm-white with black ink, the same black-and-white as the
field itself. As part of this, text drawn on accented surfaces now comes from an
`--accent-contrast` palette token instead of a hardcoded white, and the app declares a dark
colour scheme, so native controls (checkbox fields, check glyphs) render dark in both
themes. A picked theme previews immediately and Cancel puts the
old one back; open terminals repaint to match, and the choice syncs to your other devices
like every other appearance setting. The palette name is also mirrored outside the vault -
the same shape as the language mirror - so once you have picked a theme, the next start-up
draws the master-password screen in it already, and the vault's stored value corrects the
mirror the moment it opens.

**AI guardrails in settings.** The AI tab gained two controls. *Extra instructions for the
assistant* adds your own text to the assistant's system prompt — it is appended to the built-in
instructions and can never replace them, and it is capped so no prompt silently grows on every
turn. *Always-confirm commands* pins the worst commands (`rm -rf`, `mkfs`, writing to a device,
shutdown…) to the confirmation dialog even when the confirmation policy is Bypass: the list is
editable, defaults are restorable, and a test box shows which pattern catches a typed command.
Matching runs against the command as executed, never against what the assistant writes in chat,
so explanations stay free and the act is gated. Editing this list asks for the master password,
like loosening the confirmation policy itself.

**AI chat visuals.** The send/stop control moved inside the input box as an icon button — the
Enter glyph sends, a square stops a running turn — and the field's own padding keeps typed text
clear of it. Tool calls now read as human sentences with a state icon — *Looking for saved
connections…* with a spinner, then a check — and their arguments and full output expand behind a
chevron. The view re-pins to the bottom the moment you send a message, and a pulsing thinking
indicator marks the silent gaps of a running turn, so a slow answer never looks dropped. A fresh
chat greets in the middle of the panel — a quiet sparkle over a short title and a friendly
one-liner — instead of a long paragraph pinned to the top of an empty screen.

**Detached windows.** Drag a tab — an SSH session with its file pane, a Telnet terminal, a VNC or
RDP desktop, the local terminal, a plugin's log or console — out of the main window, and it opens
on its own window on the other screen; the detach button on the tab and the connection tree's
context menu do the same. Nothing reconnects: the terminal's scrollback, the folder the file pane
was showing and its live SFTP connection come along with the tab. On Windows, dragging a detached
window over the main window and releasing returns the tab to the grid; the button and the menu work
everywhere. Closing a detached window asks first — return to the main window, disconnect, or
cancel — so a misclick cannot cost a session. A tab is never lost: if a detached window dies, the
tab comes back to the grid as it last looked, and locking the vault pulls every detached tab back
to the main window before it proceeds. The session itself always stays in the main process — a
detached window is a second process of the same application that never reads the vault — so closing
one ends only the view. Any number of tabs can be out at once.

**Connection panel open at startup.** The sidebar's Connection panel now shows from the first
moment, empty state included: the connection glyph and a hint to pick a connection in the tree —
or to create one, when the vault holds none. Selecting a row replaces it with the editor exactly as
before; a selected discovery node still takes the slot. Once a connection has been opened, the
empty state is spent: closing the editor leaves the slot empty rather than bringing the hint back.
The hint and the editor occupy the same height, so swapping them does not move the boundary.

**Ping answers arrive one by one, and a re-ping button.** Latency dots no longer wait for the
slowest host: each result is published the moment its dial answers, so at startup hosts light up
as they reply. The connection toolbar gained a button that starts a fresh cycle immediately —
rows return to their pending spinners and answers stream back per host. While the cycle it started
is running the button turns into the same spinner the rows use, and a click that lands while a
cycle is already running is queued for that cycle's end instead of being dropped. Automatic
ticker cycles leave the button alone: it reflects the user's own request, not background traffic.

### Fixed

**A server without SFTP no longer makes the terminal look dead.** Connecting to an SSH server that
offers a shell but not the SFTP subsystem used to stall the whole session: the file browser's
handshake ran inline, and some servers accept the subsystem request and then neither start it nor
refuse it, leaving the client waiting forever for an init packet that never arrives. The terminal
then streamed nothing, keepalive called the connection lost, and auto-reconnect fired over a
problem that only concerns the file panel. The terminal now starts streaming the moment the shell
is up; the subsystem handshake runs beside it, and its outcome — the server's refusal, or a
10-second wait with no answer — reaches the file panel, which says why it is unavailable instead of
spinning "Connecting SFTP…" forever.

## [1.5.0] — 2026-11-04

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 (unchanged) |
| Capabilities | all 1.0.0, unchanged |
| Manifest schema | + optional `sync.paths` (additive) |
| `bundleFormat` | 1.0.0 (unchanged) |
| Vault schema | 5 (was 4) |
| Vault envelope | 1 (unchanged) |
| Audit schema | 1 (unchanged) |
| `syncProtocol` | 1.0.0 (new) |
| Sync crypto suite | 1 (new) |
| Sync record schemas | 1 for every record type (new) |
| Sync state schema (`data/sync/state.db`) | 1 (new) |
| Server store schema (`xqsyncd.db`) | 2 (new; a database from a pre-release build at 1 is copied aside as `xqsyncd.db.v1.bak` and migrated on first start) |

### BREAKING

**Vault schema 4 → 5.** The first unlock after the upgrade copies the vault aside as
`vault.age.v4.bak` and rewrites it as schema 5, which records the team vault each synced item
belongs to. xQuakShell 1.4 and older refuse a schema 5 vault rather than open it and drop that
field; to go back, restore the backup. Nothing about keys or passwords changes in the upgrade, and
no passphrase is asked for.

### Added

**Sync between your devices, through a server you run.** Settings → Sync connects a vault to
`xqsyncd`, the self-hosted sync server that ships with this release for Windows and Linux
([admin guide](docs/sync-server.md)). Everything is encrypted and signed on the device; the server
cannot read a host name, a password or a folder name, cannot alter a record, and cannot roll a vault
back or add a device without every device noticing. Signing in is one screen: paste the connect link
the server prints (`https://host:8443/#fp=…`) and the application checks the server's fingerprint
itself, or enter the address and compare the fingerprint it shows with the one its operator gave
you. Fingerprints, the device list, the sync password and Shred now sit under Advanced. A second device signs in with the sync password;
every other device announces it and can remove it, which replaces the account keys. Removing a
device you do not recognise can replace the sync password in the same step, so whoever typed it to
add that device cannot sign it in again; left empty, the device is still removed at once and the
password can be changed afterwards. Edits made offline on two devices merge field by field; the
same credential edited on both becomes a conflict you resolve, and the sync indicator turns red and
says so until you do. A change from another device that would weaken this one — turning off plugin
signature checks, loosening the lockout, replacing or deleting a known host key, a peer identity or
a key — waits for this device's master password, in a team vault as in the personal one. Sync is off until you turn it on, and needs a master password of at least 12
characters; a new sync password needs at least 12 too.

**Teams.** A team vault shares connections with other accounts on the same server. You invite a
person after comparing their fingerprint over another channel, and give them the admin, editor or
viewer role. Nobody has to read the fingerprint aloud: each person copies their contact code
(`xqs-member:name#fp=…`) from the Teams page and sends it in a chat or a mail, and pasting it into
the invite field — or into a member's row, to verify an existing member — makes the application
compare it with the key the server gives for that account. A code that does not match leaves
nothing to invite. Being invited is not joining: the invited person sees the invitation on their
Teams page with the inviter's fingerprint, and nothing from the team reaches their connections
until they accept it; declining leaves the team. A team accepted on one device is joined on all of
them. Credentials are not shared: each member binds their own key or password to
a team connection, and a member who changes a shared connection's address suspends everyone
else's binding to it until they confirm. Removing a member moves the team to new keys, so nothing
written afterwards opens for them. Each team appears in the connection tree under its own row,
below your personal connections; create a connection or folder there to keep it in the team, or
move one in and out from the tree's menu, the editor's "Stored in" field, or by dragging it onto
another vault. A move into a team links your own key or password for you, and a move back takes
that link with it as the connection's credential. A viewer sees the team's connections and can
use them, but cannot add, change or move them.

**The sync server as a container image.** Every release also publishes `xqsyncd` to
`ghcr.io/teoritty/xqsyncd` for `linux/amd64` and `linux/arm64`, tagged with the version, its minor
and major lines and `latest`; a pre-release gets its own version only. The image is the static server
binary on a distroless base, running unprivileged with its data on a volume. `xqsyncd serve --init`
initialises an empty data directory before serving and leaves an initialised one untouched, so a
container needs one command; a [Compose file](packaging/docker/compose.yaml) and the backup routine
for a containerised server are in the [admin guide](docs/sync-server.md#docker).

**Trash and Shred now.** Deleted synced items stay in a trash for the vault's retention window
(30 days by default) and can be restored. After that they are purged from the server, and within
one and a half more windows the keys that covered them are destroyed on every device. Shred now does all
of it at once.

**Plugins from your other devices.** A plugin installed on one device is offered on the others —
never installed by itself. Installing the offer runs the usual download, checksum, signature and
consent steps and then checks that the build is exactly the one your other device installed; a
release replaced behind the same tag is refused unless you accept it as a new version. A plugin may
declare files of its own (`sync.paths` in `plugin.json`) that follow you between devices; they are
written only while the plugin is stopped, and the Sync page shows what waits for a restart.

**Search across terminals.** Ctrl+Shift+F turns the sidebar into a search view, the way an editor's
search replaces its file tree: a query box with match case, whole word and regular expression
switches, the terminals to search, and every match grouped by terminal underneath. Enter and
Shift+Enter walk the matches, bringing each one's terminal to the front with the match scrolled into
view and selected; Escape hands the keyboard back to the terminal and brings the connection tree
back exactly as it was. Every match is tinted inside the terminals too, the current one brighter.
The search covers the whole scrollback, finds a word even where the terminal wrapped it onto the
next line, and follows new output while the panel is open. It works in SSH sessions, local
terminals and plugin terminals alike. It starts on the terminal you were in, and opening it with
text selected searches for that text.

The binding is not Ctrl+F, because inside a terminal Ctrl+F already belongs to the program running
there — moving the cursor in bash and zsh, paging down in vim, less and man. It can be rebound in
Settings → Hotkeys, to Ctrl+F as well for anyone who prefers it.

**Typing into several terminals at once.** Alt+M outlines every open terminal in red and puts a
number on it; click a terminal or press its number to choose it — it turns green — and press Enter.
From then on whatever you type into one of the green terminals reaches all of them, pastes included,
and the green outline stays on them so it is always clear what a keystroke will touch. Typing into a
terminal outside the group reaches that terminal alone. A terminal hidden behind another tab is
chosen by its tab, which carries the same number. In the picker, A chooses all and N none; Escape
leaves everything as it was. Alt+M again changes the group. Alt+Shift+M ends it — Escape cannot,
because it belongs to whatever runs in the terminal — as do Stop in the top bar and Enter in the
picker with fewer than two chosen; the rest of the time Alt+Shift+M reaches the terminal as usual. A terminal that closes leaves the group, and a group down to one
ends on its own. On SSH sessions each command is recorded in the audit log of every server it
reached.

All three shortcuts are listed on the start screen with the others, and can be changed in
Settings → Hotkeys, where a clash with another shortcut is reported before saving.

**Duplicating a saved connection.** Right-click a connection and choose Duplicate: an exact copy
appears directly beneath it, named "<name> - copy" in the interface language ("- копия" in
Russian), then "- copy 2", "- copy 3" as those are taken — duplicating a copy numbers it rather than
adding another suffix. With several connections selected, each is duplicated. The copy uses the same
saved passwords and keys, as two connections set up by hand to share them would; everything it owns
is its own, so editing or deleting either one leaves the other as it was. Port forwards are copied
with ids of their own, and a plugin connection's secret fields are copied into the vault under the
new connection rather than shared with the original.

**Reconnecting on its own after a dropped connection.** When an established session loses its
connection, the Reconnect button starts counting down with a spinner in it and reconnects when it
reaches zero: after 5 seconds, then 15, then 30, then every 60 seconds until the connection is back.
Clicking the button reconnects straight away, Stop retrying ends the countdown and leaves the tab as
it is, and closing the tab ends it too. The reconnected session keeps its tab's place, its tile and
the focus, and by default the terminal output stays: the scrollback and the screen are kept, a dim
"Reconnected" line marks where the new session begins, and the new shell carries on below. Only the
output is kept - programs that were running on the server do not survive the dropped connection. It works the same for SSH and for protocol plugins. Only a lost connection is retried: a
shell you left with `exit` stays closed, and a connection that failed at the first attempt — a wrong
password, an unreachable host — is not retried on a timer. Both the automatic reconnect and keeping
the terminal can be turned off in Settings → Network → Reconnect.

**Agent forwarding with keys from the vault.** A shell can now lend your keys to the server you
opened it on, so from there `git pull` from a private repository, `ssh` to the next host, and `scp`
or `rsync` to another server work without copying a key anywhere. It takes two yeses: a key allows
forwarding in the Key Manager (off for every key, including existing ones), and a connection picks
which of those keys it forwards. Every signature then asks first, naming the server that asks, the
key, the user it logs in as and where the signature will be used - the destination host by its
known_hosts name when the server's OpenSSH proves it (8.9 and later), and a plain warning when it
does not. A connection can also offer "allow for N minutes", which covers only the same key to the
same proven host in the same tab. Only logins are signed: the server cannot get a git commit or
anything else signed, cannot add, remove or lock keys, and cannot reach the agent after the tab
closes or the vault locks. Jump hosts and plugin connections never get the agent. Every request,
allowed or refused, is in the audit log by key fingerprint. Tabs with a forwarded agent carry a key
mark. The vault schema does not change; a vault saved by an older build loses these settings, which
leaves forwarding off.

### Fixed

**Built with Go 1.26.10, which fixes eleven vulnerabilities in the standard library** - in
`net/http`, `net/textproto` and `crypto/tls` (GO-2026-6603, 6605, 6607 to 6613, 6617) - that the
update check, the plugin catalogue and the embed tunnels reach, and in `crypto/x509`, which still
trusted a set of compromised intermediate certificates (GO-2026-6809) and is reached by every TLS
connection the application makes, sync included. `go.mod` now requires Go 1.26.10 itself, so a
build picks up a patched standard library because the repository says so, not because the build
machine happened to have one, and an older compiler fetches it or refuses to build.

**Connecting to a server by its IPv6 address works.** The address and the port were joined without
brackets, so `2a0f::2` with port 22 became the unparseable `2a0f::2:22`: a direct connection, a jump
host, the ping check and the host key prompt all failed or showed a wrong address for an IPv6
server. Every address is now written in its standard bracketed form, `[2a0f::2]:22`, however it was
typed in the editor, so the same server also no longer asks to be trusted again for each way its
address was spelled. Host key verification is as strict as before.

**A connection whose key or password is missing says so.** A connection naming a key or password
that is not in the vault - deleted, or never imported - failed in the tab with "Authentication
failed", which points at the server for something that was never sent to it. The tab now says the
key or password is not in your vault and to set one in the connection's editor.

**Starting xQuakShell a second time no longer risks losing what you changed in the first.** Two
copies started from the same folder each opened the vault and saved their own version of it, so
whichever saved last quietly undid the other: a key generated in one window was gone the next time
the other one saved a connection, with no error in either. Starting it again now brings the window
that is already open to the front and does nothing else. If that window cannot be found — the other
copy is still starting, or still saving on its way out — the new one waits a few seconds for it,
and then says xQuakShell is already running and closes.

Copies in different folders are separate installations with separate vaults and still run side by
side. The folder is claimed through the operating system, so a crash, a forced close or a USB stick
pulled out mid-session never leaves it marked as in use. On read-only media, where nothing can be
saved anyway, xQuakShell starts as before.

## [1.4.1] — 2026-09-26

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 (unchanged) |
| Capabilities | all 1.0.0, unchanged |
| Manifest schema | unchanged |
| `bundleFormat` | 1.0.0 (unchanged) |
| Vault schema | 4 (unchanged) |
| Vault envelope | 1 (unchanged) |
| Audit schema | 1 (unchanged) |

### BREAKING

Nothing.

### Changed

**The Plugins screen no longer shows a Marketplace tab.** Its page said only "Coming soon", so the
tab was a click that led nowhere. It returns once there is a marketplace to browse; installing from
a source or by URL is unaffected.

### Fixed

**Connecting with a passphrase-protected key asks for the passphrase.** Such a connection could
never succeed: instead of a field to type into, a system message box said a custom dialog was
needed, and the tab then failed with "Authentication failed". A dialog now asks for the key's
passphrase while the connection waits, and the key is cached afterwards as its own policy in the
Key Manager says. A mistyped passphrase asks again and says it was wrong, up to three tries.
Cancelling the dialog, or running out of tries, ends the connection with "Key passphrase was not
entered" or "Wrong key passphrase" rather than a generic failure that points at the server. Closing
the tab while the dialog is open takes the dialog down with it. The same applies to keys on jump
hosts.

**Deleting the folder you are in takes you up a level instead of showing an error.** Both file
panes — the server and the local one — reload the folder on screen after a delete, and when that
folder was the one just deleted the reload failed and opened the error dialog with a "not found"
message, leaving the pane empty. The pane now moves to the nearest parent folder that still exists,
skipping any that went with it, and says nothing: you asked for the folder to go. The same happens
when the folder disappears some other way — deleted from a terminal, from the other pane, or by
another program — the next time the pane reloads. A folder that was only expanded in the tree, not
open, is simply dropped from it.

Other listing failures, such as a folder you have no permission to read, are still reported, now
in the pane's own header like a mistyped path rather than in the dialog over the whole window.

**Opening a folder you cannot read keeps you where you were.** Double-clicking such a folder in
either file pane, or going up into one, moved the pane into it anyway: the path bar showed the
folder, the listing was empty, and the header said "permission denied". The pane now changes
folder only once the new one has been read, so it stays on the folder you were in, with its listing
still on screen and the reason in the header. Typing the path of such a folder already behaved
this way and still does. Expanding one with its arrow leaves it closed instead of open and empty.

**Cancelling a transfer no longer reports an error.** Pressing cancel on an upload, a download or a
copy in the Transfers panel stopped it and marked the row "Cancelled" — and then opened the error
dialog as well, with "context canceled" or whatever the interrupted write happened to fail with.
The same happened when cancelling while a dropped folder was still being scanned. A cancelled
transfer now ends quietly with its row saying "Cancelled"; a transfer that actually fails is
reported exactly as before.

## [1.4.0] — 2026-09-19

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 (unchanged) |
| Capabilities | all 1.0.0, unchanged |
| Manifest schema | unchanged |
| `bundleFormat` | 1.0.0 (unchanged) |
| Vault schema | 4 (unchanged) |
| Vault envelope | 1 (new axis) |
| Audit schema | 1 (unchanged) |

### BREAKING

**A vault opened by this release cannot be opened by 1.3.x or earlier.** The vault file gains an
envelope around the encrypted data, holding one small wrapped copy of the vault key per credential.
An older build reads the file, does not recognise it, and reports that the vault was written by a
newer version — it does not report a wrong password, and it does not write to the file. Your data is
intact; the older build simply cannot read it.

The upgrade happens on the first unlock and keeps the original bytes as `vault.age.v4.bak` beside
the vault, readable by the older build under the password it had then. Nothing deletes that file.

The vault *schema* — the structure inside the encryption — has not moved. Only the envelope around
it is new, which is why it appears above as an axis of its own.

### Added

**A recovery key, so forgetting your master password is no longer the end of it.** Every vault now
has a second credential: thirty-two characters, shown once, and accepted in the same field as the
password. Forget the password and you type the key instead; the next screen asks for a new password
and issues a new key, and the ones you just used stop working for good.

The key is shown exactly once, on a dialog that cannot be dismissed by clicking away or pressing
Escape, and whose Done button counts down for fifteen seconds before it can be pressed. Copy puts
the key on the clipboard; Download opens your system's save dialog and writes a text file wherever
you choose, at owner-only permissions. Once you press Done, nothing — not the application, not a
support engineer, not the file on disk — can produce that key again. Lose it and forget your
password, and the vault is gone; that is the trade being made, and the create screen now says so and
asks you to tick a box confirming you have read it.

Existing vaults get a key on their next unlock, on the same dialog. If you close the application
without pressing Done, no key was ever recorded as yours — mint a new one under Settings → Security,
which is also where you change the master password. Changing the password issues a new recovery key
and revokes the old one, on the principle that a password change is what people do when they think
their credentials have been seen.

Thirty-two characters is 160 bits, drawn from an alphabet with no I, L, O or U in it, so a zero
cannot be read as an O or a one as an l. Dashes, spaces and case are ignored when you type it back.

### Changed

**Releases are published on GitHub again, and the update check reads them there.**
<https://github.com/teoritty/xQuakShell/releases> carries every release, including 1.2.0 through
1.3.0, which were first published on GitLab. "Check for Updates", the releases link and "Open issue"
in the error dialog all point at GitHub.

A 1.2.1 or 1.3.0 build checks GitLab and will not be offered this release. Update from the
GitHub releases page once, and the check follows the right stream from then on. A 1.2.0 or older
build already checks GitHub and finds it on its own.

Installing plugins from gitlab.com is unchanged.

### Fixed

**The plugin Ping button now tells you what happened.** It always asked the plugin and the plugin
always answered; the answer was thrown away before anything could show it. A ping that succeeded
looked identical to a button that did nothing, and a ping that failed opened the application's error
modal — the same dialog a crash uses — for what is only a finding about one plugin.

The row now reports it: "Answered in 3 ms" while the ping is fresh, then back to the run state it
was showing. A plugin that does not answer says "No answer" in the warning tone on its own row, with
the reason under the pointer, and nothing modal happens. The plugin's reply — its version, whatever
else it chooses to report — is on the button's tooltip.

**"Open issue on GitLab" works from the error dialog.** It opens the browser by handing the URL to
the operating system, and on Windows that path silently refuses any URL past about 2000 characters.
A prefilled bug report carries the stack trace in its query string and is always past it, so the
button did nothing at all from the one screen it exists for, while working from Settings → About
where the link is bare. The report is now trimmed to fit, the trimming is marked in the issue itself
so nobody files half a trace believing it whole, and the full text goes to your clipboard with a
line on screen saying so. If the browser cannot be opened at all, that is now said out loud instead
of being swallowed.

### Security

**The master password no longer stays in memory while the application runs.** Each credential wraps
a random vault key, and it is that key — not the password — that the payload is encrypted to. The
password is used once, to unwrap, and then dropped. A memory dump of an idle xQuakShell no longer
contains the credential that opens every vault you own.

Saving the vault also stopped running scrypt. Encrypting the payload needs no key derivation, so the
~256 MiB transient allocation that used to accompany every edit of a connection now happens only on
unlock and when a credential is changed.

**The recovery key has its own attempt counter, stricter than the password's.** A password is typed
from memory and mistyped often; a key is read off paper, so the second attempt already waits five
seconds and the backoff climbs to five minutes. The two counters are independent, so a morning of
password typos cannot lock you out of the recovery prompt you are about to need. A wrong password
and a wrong recovery key produce one identical error, so nothing tells someone holding a stolen
vault file which half of it is the cheaper target.

Re-authenticating before something sensitive — exporting a private key, trusting a plugin — still
requires the master password specifically. The recovery key is the credential most likely to be
lying on a desk next to the machine, and it is not accepted there.

The audit log records that a key was generated, used, or revoked, and nothing else. No key, no hash
of one: the audit database is readable while the vault is locked, so anything derived from the key
stored there would be a verifier for guessing it offline. "Opened with the recovery key" is the entry
worth reading — if it was not you, someone has your paper.

**`golang.org/x/crypto` moved to v0.56.0**, which closes GO-2026-6354 and GO-2026-6355. Both
were reachable from this build. The module is what the vault's scrypt and every SSH transport
are built on, so it is not a dependency this project lets drift.

**A plugin can no longer stay alive by being refused.** Idle plugin processes are reclaimed after
five minutes of quiet, and the clock was reset the moment a call cleared the capability gate —
before the checks that decide whether the plugin holds the session it named. A plugin retrying a
call the host refuses therefore looked busier than one doing real work, and kept its process, its
memory and its sandbox for as long as the application ran, writing an audit row per attempt. A
refusal no longer counts as activity; an attempt that was made and failed still does.

**Known limitation.** The `vault.age.vN.bak` files left behind by an upgrade stay readable under the
password that was in force when they were written. Changing your password does not reach into them,
and nothing deletes them. If the old password is compromised, delete the backups yourself once you
are satisfied the current vault opens.

## [1.3.0] — 2026-08-28

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 (unchanged) |
| Capabilities | `i18n` 1.0.0 added; all others 1.0.0, unchanged |
| Manifest schema | new optional field `capabilities.i18n` |
| `bundleFormat` | 1.0.0 (unchanged) |
| Vault schema | 4 (unchanged) |
| Audit schema | 1 (unchanged) |

### BREAKING

*Nothing.*

### Added

**A terminal on your own machine, one button away.** The button beside "New connection" opens a
local shell in a tab like any other - the same renderer, the same tab bar, the same Ctrl+Shift+Q to
close it - and Ctrl+Shift+T does the same from the keyboard. Nothing is saved: no connection
appears in the tree, and closing the tab ends the shell and everything it started, so a `ping -t`
or a running build does not survive as an orphan.

Which shell it starts is a setting under Appearance, offering only the shells actually found on
this computer - PowerShell 7, Windows PowerShell or the Command Prompt on Windows; your `$SHELL`,
zsh, bash or fish elsewhere. Pick one and it applies to the next terminal you open. Pick one and
later uninstall it, and the next terminal quietly falls back to this machine's default rather than
refusing to open. On Windows the console is switched to UTF-8 before you see it, so filenames with
non-Latin characters read correctly rather than arriving as mojibake.

Two things it deliberately does not do. **It is not reachable by plugins** - no capability, no host
method, nothing in the plugin API, and two architecture tests fail if that ever changes. A plugin
is confined precisely so it cannot run arbitrary code
([ADR-018](docs/adr/018-plugin-process-isolation.md)), and a plugin able to ask for a shell would
walk around all of it. And **your keystrokes are not recorded**: an SSH session logs the commands
you submit because that trail is about somebody else's machine, while this is your own computer,
where you already have a shell history. What the audit log records is that a shell was opened and
which one it was.

A local terminal also survives locking the vault. It holds nothing from the vault, so the lock
screen hides it rather than killing whatever is running behind it.

The full reasoning, including what this does not cover, is in
[ADR-020](docs/adr/020-local-terminal.md).

**The interface has a language.** Settings -> Appearance -> Interface language switches every
caption, label and dialog in the application. English and Russian ship with it, and the change
applies as you pick it rather than after a restart: a language you are choosing is one you need to
be able to read the dialog in.

**Languages are files you can add.** Drop a `<code>.json` into `data/locales` next to the
executable and it appears in the list. A pack for a language that already ships overrides it key by
key, so correcting one phrase means a file with one entry in it, not a fork. Anything a pack leaves
out falls back to English, so a half-finished translation is a usable one.

Two things a pack on disk cannot do. It cannot reword a security warning - host key verification,
remote identity verification, plugin install consent, plugin trust policy, secret logging and every
irreversible delete take those strings from the built-in packs only, because a file able to rewrite
"the host key changed" into a reassurance would be a way to talk someone through accepting a forged
server. And it cannot inject markup: a translation is rendered as text, never as HTML. A pack may
still *add* a security string for a language that ships untranslated, which is what lets a new
language be translated in full.

The master password screen is translated too. Settings live inside the encrypted vault, so the
language code alone - not a secret - is mirrored outside it and read before the window is drawn.

**Plugins are told which language to write in.** A plugin declaring the new `i18n` capability
receives `locale` in its `initialize` handshake and an `i18n.localeChanged` notification whenever
the user switches, including when the plugin itself restarts - so a plugin that came back after a
change does not go on writing in the language it first launched under. The host sends a language
tag and nothing else; what a plugin does with it is the plugin's own business, and
`capabilities.i18n.locales` is informational rather than checked.

It is a capability of its own rather than a `ui` feature because a plugin with no interface of its
own still supplies words the user reads - node labels, action captions, confirmation text - and
should not have to claim the right to draw in order to learn what language to write them in. It
grants no privilege and raises no install-time consent. See
[ADR-019](docs/adr/019-interface-language.md).

**Logs, errors and the audit log stay English.** They are diagnostics, not interface, and a record
whose wording depends on a file in `data/locales` is not a record.

**Plugins have a screen of their own.** Managing plugins is not a setting — it is browsing a
catalogue, reading what a plugin wants, deciding whether to trust where it came from, and
installing it. That is a working surface, and it now has one, reached from the puzzle button in the
top bar rather than from a tab inside Settings.

Installed plugins are grouped by run state — Needs attention, Active, Disabled — because a list
sorted by nothing asks you to audit it. Attention comes first because the top of a list is what
gets read, and a disabled plugin is never promoted there: it is not running, so whatever is wrong
with it is not happening now. Empty groups are dropped, so a permanent "Needs attention (0)" cannot
teach anyone to skip that heading.

Each card carries the answer to the question actually worth asking about a third-party plugin in an
SSH client, which is not its version but what it can reach: signed or unsigned, the sandbox it is
confined by, and whether it can read the vault, all on the face of the card. Sources are searchable
by URL as well as by name, because the URL is what you pasted. The marketplace has a page of its
own and says "Coming soon" rather than describing a registry that does not exist yet.

One consent catalogue now serves both install origins. The old panel kept two hand-written copies
of the same six permission checkboxes, one per origin — which is how a grant added to one ends up
missing from the other. The screen decides what to *ask*; the backend still re-checks every grant
and refuses an install whose consents do not cover its warnings.

### Fixed

**The debug log window speaks your language.** Its captions rendered as raw message keys —
`logviewer.title`, `logviewer.waiting` — because the window is a separate process and the bridge
its frontend looks for was never bound there, so it had no catalogue to translate from. It now
serves its own, and the parent tells it which language to open in: the setting lives in the vault,
which that process never unlocks. Log lines themselves stay English, as before.

**The debug log window keeps up with a busy session.** With lines pouring in, the level selector
rendered as a transparent hole — the toolbar was not being repainted, because every incoming
record rebuilt the whole 5000-line list and rewrote every row on screen. Lines are now collected
per frame and rows are reused, so an arriving line adds a row instead of redrawing all of them.

**An embedded remote desktop no longer tears when the screen changes fast.** The embed tunnel was
delivering about 2.5 MiB/s against its configured 32 MiB/s, in roughly forty visible stop-go chunks
a second — which is what scrolling a remote desktop showed as a picture arriving in bands. The rate
limit was sized correctly but its burst was not: one frame, 64 KiB. The consumer of a refusal waits
25 ms and offers the same frame again, so the throughput it could reach was one burst per wait, and
the configured rate never entered into it. The burst is now one second of bandwidth, the same shape
the plugin channel bus already uses, and the configured rate is once again what limits. Nothing
downstream is sized by the burst — frames are held by the credit window and the send queue, both
counted in frames — so this costs no additional memory.

**A tile with two tabs draws only the one you are looking at.** `TileGroup` renders every tab of a
tile at once and unmounts none of them, so a view that does not hide itself when inactive shares
the space with its siblings instead of taking the tile. `SessionView` already guarded against this;
the plugin surface view did not, which showed as a plugin's tab and a session's tab splitting one
tile between them. Rarely seen before now, because a surface borrows a session's authorization and
so was rarely the second tab in its tile — a local terminal is not, which is how it surfaced.

### Changed

The Settings dialog is now one component per tab rather than 842 lines in one file, and its search
matches the words of whatever language is on screen instead of only the English ones.

**Settings has seven tabs where it had nine.** Plugins left for the screen above. Terminal folded
into Appearance, where the terminal font now sits beside the interface font it was always adjusted
against — and beside the shell a local terminal starts.

**The plugin trust policy moved to Settings → Security.** It was a page on the Plugins screen, and
it is not a fact about any installed plugin: it is what this installation demands before any plugin
runs at all, which is the same kind of question the vault lockout answers. Next to the lockout it
is also searchable, which on its own page it was not.

**About points at GitLab.** Releases and Report an Issue opened the GitHub project while releases
are published on GitLab, so both links led away from the place the running build came from.

**The debug log is quiet unless you ask for it.** The log level starts at `warn` rather than
`debug`. Nobody had chosen `debug`: the setting is stored only when you set it, and an unset value
used to resolve to the most verbose level — so every install paid for it. The cost is not
theoretical. An embed session emits five log records per video frame across the broker, the tunnel
service and the channel backend, each taking one process-wide mutex, and publishing them cost
roughly 2 microseconds and 750 bytes apiece; gated out they cost 34 nanoseconds and one
allocation. Settings -> About -> Developer still offers `debug`, `info`, `warn` and `error`, and a
level you pick is remembered.

One consequence worth knowing before you file a bug: at `warn` the log window no longer shows
plugin `stderr` or ordinary business events, because those are published at `info`. Set the level
to `info` or `debug` first, then reproduce.

## [1.2.1] — 2026-08-18

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 (unchanged) |
| Capabilities | 1.0.0, unchanged |
| Manifest schema | unchanged |
| `bundleFormat` | 1.0.0 (unchanged) |
| Vault schema | 4 (unchanged) |
| Audit schema | 1 (unchanged) |

### BREAKING

*Nothing.*

### Added

**Plugins can be installed from GitLab, not only GitHub.** A repository is registered by its URL as
before, and the host in that URL now selects which API is spoken: `github.com` and `gitlab.com` are
both accepted, everything else is still refused. Nothing about an existing repository changes — a
registration stored as a bare `owner/repo` still means GitHub, which is what it meant when it was
written.

The two platforms agree on almost nothing underneath, and the differences are handled rather than
papered over. A GitLab namespace may nest, so `gitlab.com/group/subgroup/plugin` addresses the
project it names instead of being truncated to its first two segments. GitLab publishes no
`/releases/latest` endpoint, so the newest published release is picked from the list and a release
dated in the future is skipped rather than offered as an upgrade. GitLab release assets are link
records with no download counter, so no download figure is shown for them instead of a wrong one.
Rate limiting, which GitLab reports with different headers and a different status code than GitHub,
is reported to the user as a rate limit on both.

Plugin README rendering resolves relative images and links against whichever forge the plugin came
from — GitLab serves raw files from a route on the repository itself, GitHub from a separate host —
and install provenance records which of the two a plugin was installed from.

**The application's own update check now reads GitLab releases.** Which platform it reads is one
constant in the composition root (`updateRepoForge`), because a build follows exactly one release
stream, and it follows wherever releases are actually published. From this release that is GitLab.

A 1.2.0 build checks GitHub and will therefore not offer this release; update from
<https://gitlab.com/teoritty/xQuakShell/-/releases> once, and the check follows the right stream
from then on.

### Changed

**Plugin repository URLs are validated against both hosts.** The Plugins tab is now labelled
*Repositories* rather than *GitHub*, and the add-repository field accepts a GitLab URL instead of
reporting it as malformed before it ever reaches the backend.

## [1.2.0] — 2026-08-16

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 (unchanged) |
| Capabilities | `session` 1.0.0 — gains the `trust.verifyPeer` RPC, gated on an existing capability; all others 1.0.0, unchanged |
| Manifest schema | unchanged |
| `bundleFormat` | 1.0.0 (unchanged) |
| Vault schema | 4 (unchanged — `peerTrust` is an additive, omitted-when-empty field) |
| Audit schema | 1 (unchanged) |

### BREAKING

*Nothing.*

### Added

**Peer trust: `known_hosts` for protocols that are not SSH.** A plugin that has observed the
identity of the peer it connected to can ask the host whether it is trusted, through the new
`trust.verifyPeer` RPC. An unknown or changed identity stops the session in a new `trust-required`
state and asks the user, showing a `SHA256:` fingerprint the host computes itself. Answering
"trust" records the material in the vault and reconnects; answering "reject" fails the session.

The mechanism is deliberately separate from `known_hosts` in every layer — its own vault field, its
own repository, its own dialog — so that no path exists from a plugin to the trust the SSH client
reads. What is trusted is decided by the host and not by the caller: the subject comes from the
connection record, the scope from the session binding, and the fingerprint is computed from the
bytes that will be stored. A plugin that names a subject other than the one its session connects to
is refused rather than prompted for.

**Trusted Peers**, a new screen next to Known Hosts, lists every recorded identity and revokes any
of them; the next connection to a revoked peer asks again. Trust questions, decisions and
revocations are written to the audit log, without the material.

**Plugin UI assets may now include `.wasm`.** The plugin asset CSP gains `'wasm-unsafe-eval'` —
the narrow opt-in that permits WebAssembly compilation and nothing else, already in force on the
embed broker — and `.wasm` responses carry an explicit `application/wasm`.

### Security

**A plugin could occasionally start on Linux with no sandbox while being reported as sandboxed.**
Landlock confines a thread rather than a whole process, and the shim that applies the confinement
did not check it was still on the thread it had confined. Go is free to move the work to another
thread at any moment, so between the confinement and the moment the plugin binary replaced the
shim, that move could happen — and the plugin then started outside the sandbox, with the shim
exiting successfully and the sandbox status reading as enforced. Whether it happened depended on
machine load, which is why it survived: on an idle machine the work stays where it was, and
everything looks correct.

The shim now records which thread it confined and refuses to start the plugin from any other one.
A plugin that would previously have started unsandboxed and silently now does not start at all,
and says why in the log — the same trade the sandbox already makes for every other failure it can
detect, because a plugin that is missing is a problem you can see.

Nothing about the rules themselves changed, and a plugin that was confined stays confined exactly
as before.

## [1.1.0] — 2026-08-12

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 (unchanged) |
| Capabilities | `session` 1.0.0 — `localEmbedServer` feature removed · all others 1.0.0, unchanged |
| Manifest schema | `capabilities.session.localEmbedServer` removed |
| `bundleFormat` | 1.0.0 (unchanged) |
| Vault schema | 4 (was 3 — migrated on first unlock) |
| Audit schema | 1 (unchanged) |

### BREAKING

**`capabilities.session.localEmbedServer` and the `session.reportLocalEmbed` RPC are removed.** This
was ADR-008 Mode B: an opt-in loopback HTTP server inside the plugin process. It was the only path
on which a plugin opened a listening socket of its own, and that is incompatible with the OS-level
isolation being built — a sandbox cannot deny a plugin the network and simultaneously let it serve
HTTP. Embed sessions use the host-side broker (Mode A), which is what every existing plugin already
uses.

**Who is affected:** a plugin that names `localEmbedServer` in
`requires.capabilities.session.features` is now refused at the handshake with `-32010`. Nothing else
changes. A plugin that granted `localEmbedServer` in `capabilities` without requiring it by name
still loads; the field is ignored, and the RPC it used to unlock is gone.

**Nothing that worked stops working.** The removed feature never functioned:
`HandlePluginReportLocalEmbed` returned `ErrLocalEmbedNotSupported` unconditionally, so the manifest
field parsed and the capability gate allowed the call while only the handler refused. The documented
install consent for it did not exist either — the warning was computed and never read, and the
vault grant map was never written or checked.

**The vault on-disk schema moves from 3 to 4, and every existing vault is migrated.** Private keys
are no longer stored in the shape they were imported in. Each key is now an OpenSSH private key
encrypted with bcrypt_pbkdf: an unprotected key you imported is re-wrapped under a random data key
held in the vault, and a key with its own passphrase keeps that passphrase. Before this, importing
`~/.ssh/id_ed25519` put a directly usable private key into the vault snapshot, protected only by
the vault being locked — which it is not while you are using the application.

**What you will see.** The first unlock after upgrading opens a migration screen instead of the
normal one. It lists every key that carries its own passphrase and asks for each, once. Keys
without a passphrase are converted with nothing to answer. Before anything is written, the vault is
copied to `vault.age.v3.bak` in the same directory; that copy is never overwritten and nothing
deletes it.

**A passphrase you cannot remember does not cost you the vault.** Any key can be skipped. A skipped
key keeps its original bytes, still authenticates exactly as before, and is marked as needing
attention in the key manager, where you can finish or delete it later. A passphrase entered wrongly
is treated the same way rather than failing the upgrade — the alternative would lock you out of
every connection and known host over one forgotten key.

**Downgrading is not supported.** An older build refuses a schema 4 vault by design. To go back,
restore `vault.age.v3.bak` over `vault.age`.

**No plugin version axis moved, and that is deliberate.** `pluginApi` versions the protocol envelope —
framing, handshake, lifecycle, error space — none of which changed. The `session` capability did not
take a major either: capability majors are matched exactly, so bumping it would refuse every plugin
that grants `session` until its manifest named the new number, including plugins whose behaviour is
identical either way, while catching nothing the per-feature check does not already catch. The
removal is recorded by name in `removedFeatures` (`api_contract_test.go`) and `removedSchemaFields`
(`manifest_schema_test.go`) instead, where it is reviewed rather than inferred from a number.

### Added

- **A key manager, so your SSH keys can live in the vault instead of in `~/.ssh`.** Generate a key
  (ed25519, RSA or ECDSA), import one you already have, rename it, change or remove its passphrase,
  delete it, export it, and publish its public half to a server you are already connected to. Each
  key shows its SHA256 fingerprint and its public key, and lists the connections using it.

  Every key is stored encrypted, in the format `ssh-keygen` writes. You choose what protects each
  one:

  - **The vault** — unlocking the vault is enough to use the key. This is what an imported key with
    no passphrase of its own becomes; it is no longer kept as a plain file inside the vault.
  - **A passphrase you set** — the key stays shut even while the vault is open. Nothing stored
    anywhere opens it without you.

  Per key you can also decide how long an entered passphrase is remembered (until the vault locks,
  for a set number of minutes, or never), and whether plugins may read it.

  **A connection picks its key from the manager, not from a file.** Key authentication now offers
  the keys the manager holds, with their fingerprints, and a way to add a new one without leaving
  the dialog. The old "Import Key" button, which put a file straight into the vault with no name
  and no choices, is gone — along with the RPCs behind it, so there is one way in and it is the one
  that asks the questions that matter.

  A key can be marked **never exportable** when you create it. That is permanent by design: a
  promise that a key cannot leave the vault is worth nothing if a checkbox can take it back.
  Exporting any other key asks for your master password and is recorded in the audit log.

- **Plugin processes are confined by the operating system on Windows and Linux.** A plugin now runs
  inside a Windows AppContainer or a Linux Landlock ruleset that grants it read and execute on its
  own installed files, read and write on its own instance data directory, and nothing else. Your
  SSH keys, the vault, another plugin's directory and another session's directory are denied by the
  OS rather than by the plugin's good behaviour.

  Each plugin's settings row says which boundary its running processes are actually behind, and the
  two platforms do not get the same words:

  - **Windows** reports **sandboxed**. An AppContainer is granted no network capability, so the
    plugin has no sockets at all — not outbound, not inbound, not even loopback.
  - **Linux** reports **sandboxed (files only)**. Landlock's network rules cover TCP only, and only
    on kernel 6.7 and newer, so a confined plugin can still open a UDP socket. The filesystem side
    is complete.
  - **macOS** still reports **not sandboxed**, and says why.

  Linux needs kernel 5.13 or newer with Landlock enabled; Windows needs the AppContainer profile
  API, which is present on every supported build and needs no administrator rights. Where the
  platform cannot confine a plugin it starts exactly as before and the row says so — that is not an
  error.

  **Where the platform can confine a plugin and the attempt fails, the plugin does not start.** A
  sandbox that quietly fell back to an unconfined process whenever it broke would keep reporting
  success while protecting nobody. **Settings → Plugins → Trust policy** carries the escape hatch for
  a machine the confinement will not work on — *Start a plugin unconfined if its sandbox cannot be
  applied*, off by default. A start taken under it is logged and the plugin's row reads **not
  sandboxed**.

  A plugin that reads or writes outside its own directories will now fail where it used to succeed.
  None of the published plugins do; the host performs every network and filesystem operation on a
  plugin's behalf already.

### Security

- **Changing the plugin trust policy now asks for your master password.** Adding a trusted publisher
  key, turning off *Require signed plugins*, allowing the unsandboxed fallback, or granting a plugin
  a capability all take effect only after the password is re-entered.

  These settings are the root of trust for plugin signatures: the list of trusted publisher keys is
  the only thing a manifest signature is ever checked against. They were writable through the same
  Wails bridge the UI uses, with no confirmation, so anything that got hold of that bridge — a script
  injected into the UI, a plugin with a WebView — could add its own key and then install its own
  plugin showing a *signature verified* badge. The master password never crosses that bridge, which
  is what makes it the right thing to ask for.

  **Tightening the policy still costs nothing.** Revoking a key, turning the signature requirement
  on, or taking a grant away go through without a prompt. A security control that charges you to
  switch it on is one that stays off.

- **A plugin release asset is no longer installed without a checksum to verify it against.** If a
  release publishes no `SHA256SUMS` (or `checksums.txt`), or leaves the asset you are installing out
  of it, the install now stops. The `.xqsp` bundle path has always required checksums; the
  bare-binary path skipping them was an asymmetry rather than a policy, and it left TLS to
  github.com as the only thing between a tampered release and your machine.

- **A failed `SHA256SUMS` download is now an error instead of "this release has no checksums".**
  The two were the same value internally, so a rate limit, a 5xx, or a dropped connection silently
  turned integrity checking off and nothing reported it. Failing one HTTPS request — not forging it,
  just failing it — was enough to get an unverified install.

- **The plugin binary inside a release archive is taken from the path the manifest declares.** It
  used to be found by searching the whole extracted tree for the file's *base* name and taking
  whichever the directory walk reached first. An archive containing both `a/plug` and `bin/plug`
  installed `a/plug`, because `a` sorts before `bin` — so whoever wrote the archive could plant a
  decoy beside the real binary and the decoy is what got the execute bit and got launched. A
  tarball wrapped in a single top-level directory, which is how they are usually built, still works;
  anything more ambiguous is now refused rather than guessed.

- **A new vault requires signed plugins by default.** This was off because the setting is a boolean
  that defaults to false, not because anyone chose it. Existing vaults keep whatever they have —
  false there may have been deliberate, and overriding a security setting a user picked is its own
  kind of wrong. Those installations are covered by the mandatory checksum above and by the master
  password now being required to turn the setting off.

- **The host key you accept is now the one the server actually presented.** The prompt used to send
  the host name and the key back to the backend as arguments, so the frontend was telling the
  backend what to trust. Anything reaching the Wails bridge could call it with a host it had never
  connected to and a key of its own, and silently replace the recorded key for, say, your production
  server. The backend now reads both from the session that is waiting on the prompt; the only thing
  the UI supplies is your answer.

- **`AddKnownHost` is gone.** It wrote an arbitrary host-and-key pair straight into the vault with no
  connection, no prompt and no confirmation — and nothing in the UI used it. Trust for a host the
  user had never reached could be planted in advance, and the first-connection prompt then never
  appeared because the key already matched. Removing a known host is unchanged.

- **A host with more than one key no longer raises a false "host key changed" alarm.** OpenSSH keeps
  several keys per host — commonly Ed25519 and RSA — and the check stopped at the first entry whose
  host matched. If the server negotiated the key recorded second, you were told the host key had
  changed and you might be under attack, on a perfectly good connection. Every recorded key for the
  host is now considered; a mismatch is reported only when none of them match.

- **Accepting a changed key keeps the host's other keys.** It used to delete every entry for the
  host. Combined with the false alarm above, one spurious warning permanently destroyed a key you
  had verified. Only the key of the same type is replaced.

- **Hashed `known_hosts` entries are understood.** Trust imported from an OpenSSH file written with
  `HashKnownHosts` matched nothing, so hosts you had already verified came back as unknown and you
  were walked through first-contact verification again — which is exactly the moment worth
  attacking.

- **A remote forward that binds beyond the SSH server's loopback now has to be asked for.** Such a
  rule publishes whatever its target resolves to *on your machine* to every host that can reach the
  server — a target of `127.0.0.1:22` means your own SSH daemon, on the server's network. It was
  reachable by writing one string into a saved connection, with nothing to acknowledge and nothing
  shown. Ordinary loopback remote forwards are unaffected.

  **If you already have such a rule** it will refuse to start until you tick the new acknowledgement
  on it, in the connection's forward rules.

- **A loopback-only forward now verifies where it actually bound.** The rule was checked as a
  string, and `localhost` means whatever the resolver says it means — a line in the hosts file
  points it at an external interface and a forward the validator called loopback-only listens to
  the local network. The listener's real address is now checked, and one that landed somewhere
  routable is closed rather than served.

- **The SSH algorithms this client will negotiate are now written down instead of inherited.** They
  used to be whatever the vendored crypto library defaulted to, which moves when the dependency is
  bumped, with no review and nothing that fails when it does. SHA-1 host key signatures (`ssh-rsa`),
  DSA, the SHA-1 key exchanges, CBC ciphers, RC4 and HMAC-SHA1 are all excluded; everything a
  current OpenSSH server offers is kept.

- **A server offering an RSA host key below 2048 bits is refused.** Algorithm negotiation cannot
  catch this — `rsa-sha2-256` is a sound signature algorithm and says nothing about the size of the
  key signing with it — so a 1024-bit host key arrived through a policy that correctly refused
  `ssh-rsa`. The connection now stops before the trust prompt, because accepting it would record a
  key an attacker can factor as the thing every later connection is checked against.

- **Master password attempts are now rate-limited.** There was no limit of any kind: the unlock
  call went straight through to the vault, so anything that could reach the Wails bridge could guess
  in a loop as fast as the machine allowed. The key derivation made each guess expensive but never
  made the ten-thousandth harder than the first.

  Three attempts cost nothing; after that the wait doubles from one second, capped at thirty. It is
  a delay and not a lockout, and the count is deliberately not written to disk — a vault that
  refuses its owner after N wrong guesses is a denial of service anyone who can reach the prompt can
  trigger. Repeated failures are logged.

- **A plugin can no longer raise its own resource limits.** `channel.maxConcurrent`,
  `channel.maxThroughputKbps` and a tunnel provider's `maxConcurrentChannels` were read out of
  `plugin.json` and used as the host's limit whenever they were greater than zero — but
  `plugin.json` is the plugin's own file, so a plugin asking for a million concurrent channels got
  a million. Declaring *less* than the host default still works and is still honoured; declaring
  more is now capped.

- **The install screen now names the filesystem paths a plugin is asking for.** It used to say
  "Read files in declared sandbox paths" and list none of them, while nothing validated what was
  declared — so a plugin asking for `/` or `C:\` was presented to you in the language of a sandbox.
  The paths are listed the way the outbound network patterns always have been, and a grant that
  covers your whole filesystem or home directory is called out as such.

- **Uninstalling a plugin now revokes what you granted it.** Capability grants — secret access,
  auth provider, tunnel provider, multi-session, arbitrary network — were stored against the
  plugin's id and left behind when the plugin was removed, along with its disabled marker. The id
  is chosen by the plugin author and verified against nothing, so anything installed later under
  that id inherited consent you gave to something else. Uninstalling is the natural way to take a
  permission back, and now it does.

- **A plugin download can no longer be redirected off TLS.** The URL for a release asset arrives
  inside the GitHub API response rather than being built locally, and it was followed with the
  default HTTP client — which walks up to ten redirects anywhere, including from `https` to plain
  `http`, and says nothing. The asset itself is checksum-verified now, but `SHA256SUMS` is fetched
  by the one path that cannot be (it is the list), so the transport is the only thing protecting
  the file everything else is checked against. A chain that starts on TLS must stay on it, and a
  redirect onto anything that is not HTTP or HTTPS is refused outright.

- **Declining a plugin install no longer leaves it on disk.** The plugin was copied into place
  before your consent was checked, and a refusal returned an error without removing it — so the
  files stayed, and the next start of the application discovered them and loaded the plugin you had
  just declined. A refused install is now cleaned up.

- **Deleting a plugin's `SHA256SUMS` no longer disables its integrity check.** An installed plugin is
  verified against that list every time it loads, but the check fell through to "fine" whenever the
  list simply was not there — so anyone able to edit a plugin's files could also remove the file they
  would have been checked against, and the modified plugin loaded silently. Every plugin you install
  is given a `SHA256SUMS`, so its later absence is not a plugin that shipped without one; it is a
  plugin that had one and does not any more, and that now refuses to load.

- **A plugin can no longer write terminal control characters into the log.** Its output reaches the
  log window, the application log and the process stderr a developer or a CI job reads. The window
  renders it as text, but a terminal obeys what it is sent — a carriage return rewrites the line
  already printed and an escape sequence clears the screen, so a plugin could compose a log line
  saying whatever it liked and erase the one above it. Control characters are now stripped; tabs and
  ordinary text, including non-Latin scripts, are untouched.

- **A plugin can no longer flood the application with concurrent requests.** Every request a plugin
  sent was handled on its own goroutine with no ceiling, and only log writes were rate limited — so a
  plugin could issue them as fast as the pipe carried them and the application grew a goroutine for
  each one. A plugin's own process is memory-capped; the application is not. At most 64 of a
  plugin's requests are now handled at once, and the rest are answered with a rate-limit error
  rather than queued.

- **A recursive permission change no longer widens itself when something goes wrong.** Recursive
  chmod and chown take a scope — files, directories, or both — and an unrecognised value became
  *both*, the widest of the three. So a typo, or a mismatch between the interface and the backend,
  quietly applied the change to everything under the directory instead of the part you asked for.
  An unrecognised scope is now an error, and a scope that was never set changes nothing at all.

- **A hostile server can no longer hang the client with an endless directory tree.** Walking a remote
  directory — to plan a download, or to apply a recursive permission change — recursed as far as the
  server said the tree went, and the structure is the server's to invent. A tree with no bottom costs
  a compromised or malicious server nothing to serve, and the client either ran out of stack or grew
  its file list until it ran out of memory; stopping it needed you to notice and cancel. Walks now
  stop at a depth and an entry count, and say so rather than quietly returning half a tree.

- **Asking the application to open a downloaded file no longer runs it.** "Open with the system
  default application" handed the path straight to the operating system, and for an executable the
  operating system's answer is to run it — so anything that could put a file on your disk and then
  ask for it to be opened had a way to execute code as you. Executables, script hosts, installers,
  and the shapes that only look like documents (`.lnk`, `.url`, `invoice.pdf.exe`) are now refused
  on that path. Opening a file in an editor you named is unchanged: the file is an argument to the
  program you chose, so nothing runs it.

- **A remote file whose name lies about what it is no longer reaches your disk.** The SFTP server
  controls every byte of a directory listing, and three shapes were getting through: a name carrying
  a right-to-left override, which renders `gnp.<RLO>exe` as `exe.png` so the extension you read is
  not the extension the file has; a Windows device name like `CON` or `NUL.log`, where writing the
  download opens the console and the transfer reports success having stored nothing; and a trailing
  dot or space, which Windows silently strips so `report.txt.` overwrites `report.txt`. Ordinary
  names in any script — Arabic, Hebrew, Cyrillic, CJK — are unaffected, and the Windows rules apply
  only on Windows, where they are rules.

### Fixed

- **A plugin's channel can no longer be pointed somewhere it was never authorized for.** Each
  channel resolves and checks its destination when it is opened, and the code required — in a
  comment — that every open get its own backend to hold that decision. Nothing enforced it, so a
  wiring change that shared one backend would have let a second channel overwrite the destination
  the first was approved for: the authorization still happens, for a target that is no longer the
  one in use. Every backend now refuses to be authorized twice.

- **A plugin can no longer exhaust the application's memory by listing a directory, or ask the
  filesystem for a file of exabytes.** Listing read every entry of a directory before anything was
  filtered, and a plugin can fill a directory it is allowed to write to; the plugin's own process is
  memory-capped, the application is not. Listings are now bounded, and a directory past the bound is
  refused with a distinct error rather than quietly returned short. Separately, a write at an offset
  near the maximum of a 64-bit integer wrapped the size check into a negative number and passed it,
  reaching a seek far beyond any legal file size. The offset is now bounded before it is added to.

- **"Do not allow private networks" now covers the networks Go does not call private.** A plugin
  granted arbitrary outbound access, with private networks declined, could still reach anything in
  `100.64.0.0/10` — the range Tailscale, ZeroTier and carrier-grade NAT use, which is to say the
  user's own machines — because the standard library's definition of "private" is RFC 1918 and
  nothing else. The same held for `0.0.0.0/8`, which reaches the local host on Linux and macOS, and
  for an IPv4 address smuggled inside an IPv6 one: `64:ff9b::7f00:1` and `2002:7f00:1::` are
  127.0.0.1 on a network that routes them, and both read as ordinary public addresses. All of these
  are refused now. A plugin whose manifest names such an address outright still reaches it — that is
  consent you gave when you installed it.

- **A download that fails partway no longer destroys the file it was replacing.** The local file was
  opened and truncated before the first byte arrived, so a dropped connection left you with neither
  the old copy nor the new one — and what remained wore the real name, with nothing to say it was
  incomplete: a truncated archive, a config missing its tail, a binary that no longer runs. A
  dropped connection costs a hostile server nothing to arrange. Downloads now write alongside the
  destination and take its name only once the last byte has landed, so an interrupted one leaves
  what was already there untouched. Downloaded files are also no longer created readable by every
  other account on the machine.

- **The number of concurrent transfers and the transfer connection timeout are now bounded on the
  backend.** Both had a floor and no ceiling, unlike every other numeric setting. The settings
  dialog offers 1–16 and 5–300 seconds, but an HTML `max` attribute constrains the dialog, not the
  RPC behind it — and the concurrency figure becomes the transfer slot count directly, so an
  out-of-range value is that many simultaneous SFTP operations with their goroutines and buffers.
  The stored bounds are the ones the dialog already showed, so no existing configuration changes.

- **A plugin can no longer read any private key belonging to a connection it was invoked for.**
  Holding the vault capability used to be enough to be handed the raw private key, and the cached
  passphrase with it — a decision far too coarse for "this third-party binary may read this
  particular key". Both are now off unless you turn them on for that key, including for keys that
  predate the setting, and every release is recorded in the audit log by fingerprint.

- **A remembered key passphrase can now be made to expire.** It used to be held until the vault
  locked, with no way to bound it, so an unlocked machine left unattended went on being able to
  authenticate indefinitely.

- A plugin's `TMPDIR` was never set, only `TEMP` and `TMP`, so on Linux and macOS every plugin's
  temporary files went to the shared `/tmp` instead of its own instance directory.
- **Plugin settings could not be saved.** `SaveSettings` deliberately carries the stored plugin
  section across so that changing the theme cannot clear a capability grant — and that also
  discarded what the plugin settings dialog itself wrote, so "require signed plugins" silently never
  persisted. The dialog now writes that section through its own path, merging onto the stored copy
  rather than replacing it.
- **On Windows, a plugin could be refused access to its own files if your account name is long.**
  Windows gives such a profile an 8.3 alias — `C:\Users\RUNNER~1\…` alongside
  `C:\Users\runneradmin\…` — and the checks that keep a path inside its allowed directory resolved
  one side of the comparison to the canonical long form while leaving the other in whatever spelling
  it arrived. The two never matched, so reading or writing inside the plugin's own data directory
  came back as `plugin capability denied`, an installed plugin's own binary could be reported as
  escaping its bundle, and its UI assets were served as `403`. The same comparison guards SFTP and
  the local file manager.

  **Who is affected:** anyone on Windows whose account name is longer than eight characters or
  contains a space, which is most people. Both sides are now compared in the same spelling.
- **A path that is not valid UTF-8 could hang the check that decides whether a path escaped its
  root.** Windows accepts such a string as a UNC volume name and hands back a replacement character
  when it resolves it, after which the standard library's path comparison spins forever. This is
  hardening rather than a defect anyone hit: the roots involved come from the application's own
  configuration and not from anything a user or a remote host supplies, and no shipped code path is
  known to reach it. It was found by fuzzing the plugin sandbox's arguments. Such a path is now
  refused outright, in the deny direction, on every entry point.
- **The Windows executable now carries a readable version.** Its properties dialog showed no
  product name, product version or copyright, because the version resource Wails ships by default
  labels its string table with the language-neutral id `0000`, which `VerQueryValue` cannot look
  up. The build now labels it `0409` and stamps the numeric product version as well as the file
  version, so the Details tab agrees with the version the About panel reports.

### Removed

- `capabilities.session.localEmbedServer` manifest field, its `localEmbedServer` feature id, and the
  `session.reportLocalEmbed` RPC together with the dead `localEmbedServerAccessGranted` vault
  settings map, which nothing ever read or wrote.

## [1.0.0] — 2026-08-10

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 |
| Capabilities | `network` 1.0.0 · `filesystem` 1.0.0 · `events` 1.0.0 · `vault` 1.0.0 · `session` 1.0.0 · `auth` 1.0.0 · `tunnel` 1.0.0 · `channel` 1.0.0 · `discovery` 1.0.0 · `ui` 1.0.0 |
| Manifest schema | unchanged |
| `bundleFormat` | 1.0.0 (new axis) |
| Vault schema | 3 |
| Audit schema | 1 (new axis) |

All four public contracts are frozen as of this release: the plugin API, the `plugin.json` schema,
the on-disk data formats, and the bundle format. Breaking any of them now requires a major bump on
that axis and a deprecation window.

### BREAKING

Nothing.

### Added

- `bundleFormat` — the `.xqsp` archive layout is now a version axis of its own, declared in
  `plugin.json` and independent of `pluginApi`. Omitting the field means `1.0.0`, so bundles
  published before it existed install unchanged.
- The vault is copied aside before any future schema migration, named after the version being left
  behind (`vault.age.v3.bak`). Existing backups are never overwritten and nothing deletes them.
- The audit database records its schema version in `PRAGMA user_version`.
- An update check: the app tells you when the release you are running has been superseded, since
  only the latest release is supported. It runs once the vault is unlocked (the setting permitting
  it lives in the vault), makes one anonymous request, downloads and installs nothing, is recorded
  in the audit log, and can be turned off under Settings → About.

### Fixed

- **The audit log was silently broken on any database carried across an upgrade.** Schema creation
  was a single `CREATE TABLE IF NOT EXISTS` block, which does nothing against a table that already
  exists, so columns added after the first release (`category`, `connection_name`, `host`,
  `username`, `redacted`) never reached an existing `audit.db` and every insert failed at runtime.
  Opening the database now reconciles it against the expected columns and repairs it in place.
- A vault written by a newer build is now distinguished from one that predates this build. The two
  need opposite actions from the user and previously produced the same unmapped error, shown raw.
- **Saving settings wiped plugin trust.** `AppSettingsDTO` never carried the plugin section, and the
  save assigns the whole settings struct, so changing the theme cleared `RequireSignedPlugins`,
  every granted capability and the disabled-plugin list.

## [1.0.0-rc.3] — 2026-08-07

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 |
| Capabilities | all 1.0.0; `ui` added |
| Manifest schema | `capabilities.ui`, `contributions.views`, `contributions.discoveryIcons` added |
| `bundleFormat` | not yet an axis |
| Vault schema | 3 |
| Audit schema | not yet an axis |

### BREAKING

Nothing for plugins built against rc.2. A plugin that contributes a UI must now publish `.xqsp`
bundle assets rather than a bare binary — a bare binary carries no `ui/` tree, so those files were
missing and every request for them returned 404. Installs of such a plugin are refused with that
reason instead of failing later.

### Added

- Plugin UI surfaces (ADR-015): plugins draw their own tabs, dialogs and node-details panels; a
  `ui` capability declares which surfaces they may use.
- Plugin dialogs with a shared field renderer, wire-schema validation and audited submissions.
- Discovery node details, verbs and a sidebar panel; a plugin-marked action can be bound to Delete.
- `keyValue` and `code` field types in both the connection editor and plugin dialogs.
- The GitHub install route can carry a whole `.xqsp` bundle and picks it over a bare binary.
- Size, function and comment budgets for Go and the frontend, with a ratchet on recorded debt.
- `make gates` runs every pre-merge check in one command; nightly mutation testing with a ratchet.

### Fixed

- IPC routing keys on a message's method rather than its id.
- A plugin surface keeps its viewer mounted across state changes and can become a tab.
- An auth RPC is audited whichever entry point it arrives through.
- `discovery.publishDetails` is rate-limited on the shared discovery budget, and action text is
  sanitized and bounded.

## [1.0.0-rc.2] — 2026-08-04

First tagged pre-release: a portable SSH client with an encrypted vault, terminal, SFTP, bastion
chains, audit logging and a versioned plugin system.

### Compatibility

| Axis | Version |
|---|---|
| `pluginApi` | 1.0.0 — frozen here (ADR-012) |
| Capabilities | `network`, `filesystem`, `events`, `vault`, `session`, `auth`, `tunnel`, `channel`, `discovery`, all 1.0.0 |
| Manifest schema | `requires{}` introduced; `minCoreVersion` rejected |
| `bundleFormat` | not yet an axis |
| Vault schema | 3 |
| Audit schema | not yet an axis |

### BREAKING

`minCoreVersion` is no longer accepted in a manifest; declare `requires{}` instead. No plugin ever
shipped against the pre-1.0 API, so nothing in the wild needed migrating.

### Added

- Plugin API versioning (ADR-012): a frozen protocol envelope plus independently versioned
  capabilities with named feature flags, negotiated at install and re-checked at `initialize`.
- Plugin-drawn discovery subtrees inside the connection tree (ADR-014).
- Binary duplex channel bus for plugins (ADR-011) and embedded session surfaces (ADR-008).
- Explicit vault creation split from unlocking, with an offline password strength meter.
- `ssh_config` import with includes, wildcards and proxy jump.
- FileZilla-style transfer conflict resolution and a live scanning counter.
- Tag-driven release workflow; portable Windows and Linux archives with checksums.
