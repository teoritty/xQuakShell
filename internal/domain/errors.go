package domain

import "errors"

// ErrUnknownHost indicates the remote host key is not present in known_hosts.
var ErrUnknownHost = errors.New("unknown host: key not in known_hosts")

// ErrHostKeyMismatch indicates the remote host key differs from the one stored in known_hosts.
var ErrHostKeyMismatch = errors.New("host key mismatch: remote key differs from known_hosts")

// ErrInvalidConnectionConfig indicates a connection has invalid or missing fields.
var ErrInvalidConnectionConfig = errors.New("invalid connection configuration")

// ErrVaultLocked indicates an operation requires the vault to be unlocked first.
var ErrVaultLocked = errors.New("vault is locked")

// ErrVaultDecryptFailed indicates decryption of the vault failed (wrong master password or corrupted data).
var ErrVaultDecryptFailed = errors.New("vault decryption failed")

// ErrVaultNotFound indicates no vault file exists yet; the master password must be created first.
var ErrVaultNotFound = errors.New("vault not found")

// ErrVaultAlreadyExists indicates a vault file is already present and must not be overwritten.
var ErrVaultAlreadyExists = errors.New("vault already exists")

// ErrMasterPasswordTooShort indicates the proposed master password is below the minimum length policy.
var ErrMasterPasswordTooShort = errors.New("master password is too short")

// ErrVaultVersionTooNew indicates the vault was written by a newer build than this one. The two
// directions are separate errors because only one of them is recoverable here: a newer file must
// never be touched — this build would have to guess at fields it does not know, and writing back
// what it understood would silently drop the rest — while an older one is a migration this build
// could perform. Collapsing both into one error costs the user the difference between "install the
// newer version again" and "let it upgrade your data".
var ErrVaultVersionTooNew = errors.New("vault was written by a newer version of the application")

// ErrVaultVersionTooOld indicates the vault predates the oldest schema this build can migrate.
var ErrVaultVersionTooOld = errors.New("vault needs migrating to the current schema")

// ErrVaultMigrationRequired indicates the vault opened but is one schema behind, so it must go
// through the migration flow before anything reads or writes it. It is distinct from
// ErrVaultVersionTooOld because this one is recoverable in place and the UI acts on it by
// starting a wizard rather than by telling the user to install another build.
var ErrVaultMigrationRequired = errors.New("vault must be migrated before it can be opened")

// ErrNoStableRelease indicates the project has no published stable release to compare against —
// only drafts or pre-releases. It is not a failure the user needs to see: it means there is nothing
// to upgrade to, which is indistinguishable from being up to date.
var ErrNoStableRelease = errors.New("no stable release published")

// ErrSessionNotFound indicates no active session exists with the given ID.
var ErrSessionNotFound = errors.New("session not found")

// ErrSessionAlreadyExists indicates a session for the given connection is already open.
var ErrSessionAlreadyExists = errors.New("session already exists for this connection")

// ErrIdentityNotFound indicates the requested SSH identity does not exist in the vault.
var ErrIdentityNotFound = errors.New("SSH identity not found in vault")

// ErrPassphraseRequired indicates an encrypted private key needs a passphrase to be parsed.
var ErrPassphraseRequired = errors.New("passphrase required for encrypted private key")

// ErrIdentityInUse indicates a key cannot be deleted because connections still reference it.
// Deleting it anyway would leave those connections pointing at nothing and failing only at
// connect time, long after the action that broke them.
var ErrIdentityInUse = errors.New("SSH identity is still used by connections")

// ErrKeyNotExportable indicates the identity was created with the non-exportable flag set.
var ErrKeyNotExportable = errors.New("SSH identity is marked non-exportable")

// ErrKeyPassphraseWrong indicates the supplied passphrase did not unwrap the stored key. It is
// distinct from ErrPassphraseRequired: one means "you gave nothing", the other "you gave the
// wrong thing", and only the second should count towards a retry limit.
var ErrKeyPassphraseWrong = errors.New("wrong passphrase for SSH identity")

// ErrPassphrasePromptCancelled indicates the user dismissed the passphrase prompt a connection was
// waiting on. It is not ErrPassphraseRequired: nothing is wrong with the key, the user chose not
// to open it, and the connection ends without counting a failed attempt.
var ErrPassphrasePromptCancelled = errors.New("passphrase entry cancelled")

// ErrNoPendingPassphrasePrompt indicates an answer arrived for a passphrase prompt that is not
// waiting: already answered, abandoned because its session closed, or never raised.
var ErrNoPendingPassphrasePrompt = errors.New("no passphrase prompt is waiting for this request")

// ErrMigrationPending indicates the identity still holds its pre-v4 bytes because its passphrase
// was skipped during migration, and the requested operation needs the normalised form.
var ErrMigrationPending = errors.New("SSH identity migration is not finished")

// ErrUnsupportedKeyAlgorithm indicates a key generation request named an algorithm or size the
// application does not produce.
var ErrUnsupportedKeyAlgorithm = errors.New("unsupported key algorithm or size")

// ErrIdentityNameRequired indicates an identity was saved without a label to show in the UI.
var ErrIdentityNameRequired = errors.New("SSH identity label must not be empty")

// ErrFolderNotEmpty indicates a folder still contains connections and cannot be deleted directly.
var ErrFolderNotEmpty = errors.New("folder is not empty")

// ErrPasswordNotFound indicates the requested password entry does not exist in the vault.
var ErrPasswordNotFound = errors.New("password not found in vault")

// ErrFolderNotFound indicates the requested folder does not exist.
var ErrFolderNotFound = errors.New("folder not found")

// ErrDirectoryNotFound indicates a file pane asked to list a directory that does not exist, most
// often because it was just deleted while the pane was showing it. It is distinct from other
// listing failures because the pane answers it by moving to the nearest parent that still exists,
// not by reporting an error.
//
// Its message is part of the contract with the frontend: Wails hands a rejected call over as its
// message alone, so the pane recognises this error by the text. Change it together with
// frontend/src/lib/fileTree/missingDir.ts.
var ErrDirectoryNotFound = errors.New("directory not found")

// ErrCircularFolder indicates a folder move would create a circular parent chain.
var ErrCircularFolder = errors.New("circular folder hierarchy detected")

// ErrVaultMismatch is a connection or folder placed in a folder of another synced vault. The item
// would sync to its own vault while its folder synced to the other one, and every other member of
// either vault would receive an item whose folder they do not have - which the tree cannot show.
// Changing vaults is a move, never a folder change.
var ErrVaultMismatch = errors.New("that folder is in another vault; move the item there instead")

// ErrConnectionNotFound indicates no connection exists with the given ID.
var ErrConnectionNotFound = errors.New("connection not found")

// ErrForwardRuleNotFound indicates the requested forward rule does not exist on the connection.
var ErrForwardRuleNotFound = errors.New("forward rule not found")

// ErrRemoteFileNotFound indicates a remote path does not exist. It is separate from an empty
// read because a caller about to rewrite the file needs to know whether it is creating one.
var ErrRemoteFileNotFound = errors.New("remote file not found")

// ErrRemoteFileTooLarge indicates a whole-file read hit its size cap. The cap protects the
// process from being pointed at an enormous file by accident or by a hostile server.
var ErrRemoteFileTooLarge = errors.New("remote file is too large to read whole")

// ErrAuditLogWrite indicates an audit log entry could not be persisted.
var ErrAuditLogWrite = errors.New("failed to write audit log entry")

// ErrPluginTrustReauthRequired indicates a plugin-settings change would weaken the plugin
// trust anchor and the master password supplied with it did not verify.
//
// It deliberately does not distinguish a wrong password from a locked vault: the caller is
// the Wails bridge, and telling untrusted code which of the two it hit turns this check into
// an oracle for the master password.
var ErrPluginTrustReauthRequired = errors.New("changing plugin trust settings requires the master password")

// ErrAIReauthRequired indicates a change to the AI confirmation policy would ask the user to
// confirm less than before, and the master password supplied with that change did not verify.
//
// It answers a wrong password and a locked vault identically for the same reason
// ErrPluginTrustReauthRequired does: the caller is the Wails bridge, and an answer that says which
// of the two it hit turns this check into an oracle for the master password.
var ErrAIReauthRequired = errors.New("changing the AI confirmation policy requires the master password")

// ErrNoPendingHostKey indicates a host key decision was submitted for a session that is not
// waiting on one.
//
// It is refused rather than treated as a plain "add": without a pending key from a real handshake
// there is nothing for the user's decision to be about, and accepting it would let the caller
// write trust for a host nobody connected to.
var ErrNoPendingHostKey = errors.New("session has no host key awaiting verification")

// ErrForwardBindNotLoopback indicates a forward that promised a loopback-only listener actually
// bound to a routable address.
//
// The promise is validated as a string, and a string is not a fact: "localhost" means whatever the
// resolver says it means, so a hosts-file entry can point a loopback-only forward at an external
// interface. This is raised when what the kernel bound disagrees with what the rule claimed.
var ErrForwardBindNotLoopback = errors.New("forward listener did not bind to loopback")

// ErrUnlockThrottled indicates too many consecutive master password failures; the next attempt is
// refused until the backoff elapses.
//
// It is a delay, not a lockout. A vault that refuses its owner permanently after N wrong guesses is
// a denial of service anyone who can reach the prompt can trigger.
var ErrUnlockThrottled = errors.New("too many failed unlock attempts")

// ErrRecoveryKeyNotSet indicates this vault has no recovery key wrap, so there is nothing a
// recovery key could open. A vault reaches that state by being created before recovery keys
// existed, or by having its one-time key issued and never acknowledged.
var ErrRecoveryKeyNotSet = errors.New("this vault has no recovery key")

// ErrRecoveryKeyUnavailable indicates the freshly issued key is no longer held in memory, because
// the user acknowledged it or the application restarted. It is not an error condition in the vault;
// it is the one-time display having already happened.
var ErrRecoveryKeyUnavailable = errors.New("no recovery key is waiting to be saved")

// ErrVaultEnvelopeTooNew indicates the vault envelope on disk was written by a newer build. It is
// separate from ErrVaultVersionTooNew because the envelope is outside the ciphertext: this one is
// detected without any credential at all, so it is what an out-of-date build reports instead of
// looking like a wrong password.
var ErrVaultEnvelopeTooNew = errors.New("vault was written by a newer version of the application")

// ErrRecoveryResetRequired indicates the vault was opened with the recovery key and is waiting for
// a new master password. The data is readable, but nothing else may proceed until the credential
// that was forgotten has been replaced.
var ErrRecoveryResetRequired = errors.New("a new master password must be set before continuing")

// ErrLocalTerminalUnsupported indicates this machine cannot host a local terminal at all.
//
// In practice this is Windows before 10 build 17763, where the pseudo-console API the terminal is
// built on does not exist. Nothing detects that at build time, so it surfaces as a failure to open
// the first pseudo-terminal and has to be told apart from an ordinary start failure: one means the
// feature will never work here and the button should say so, the other is worth retrying.
var ErrLocalTerminalUnsupported = errors.New("this system does not support a local terminal")

// ErrLocalTerminalNotFound indicates no open local terminal has the given ID.
var ErrLocalTerminalNotFound = errors.New("local terminal not found")

// ErrExecutableSystemOpen indicates a request to open a file with its default application was
// refused because the operating system would run it rather than show it.
//
// The distinction the refusal rests on: opening with a NAMED application passes the file as an
// argument, so `notepad payload.exe` displays bytes. Opening with the default association is the
// operating system deciding what to do, and for an executable it decides to run it.
var ErrExecutableSystemOpen = errors.New("refusing to open an executable file with the system default application")
