package vault

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"filippo.io/age"

	"xquakshell/internal/domain"
)

// vaultKey is the vault's age identity as a session holds it.
//
// The interface rather than the concrete type is what lets two formats coexist on disk: a version
// 1 envelope wraps an X25519 key, a version 2 one wraps age's hybrid post-quantum key, and an
// upgraded vault carries one of each until both credentials have been rotated.
type vaultKey interface {
	age.Identity
	String() string
}

// newVaultKey mints the key the payload is encrypted to.
//
// It is an age identity rather than a passphrase because nothing about it needs stretching: it
// is machine-generated entropy that no human ever sees or types. The expensive scrypt pass
// belongs on the credentials that wrap it, where the secret is a password someone chose.
//
// The hybrid identity is the post-quantum move. A payload encrypted to an X25519 recipient can be
// copied today and opened once a quantum computer can derive the shared secret from the recipient
// stanza sitting in the file header, which makes every vault file already in the wild harvestable
// now. age's hybrid recipient is an ordinary age v1 recipient type, so only the key changed;
// envelope version 2 exists to make that change visible to a build that cannot open the result.
//
// This is the change 493c42a deferred on main: the migration to the hybrid key arrives here as
// its own ADR-017 move - envelope version 2, backup before rewrite, X25519 kept for reading
// unconverted vaults - rather than inside a dependency bump.
func newVaultKey() (vaultKey, error) {
	key, err := age.GenerateHybridIdentity()
	if err != nil {
		return nil, fmt.Errorf("vault key generate: %w", err)
	}
	return key, nil
}

// recipientOf maps a vault key to the age recipient the payload is encrypted to.
//
// Both concrete identities have a Recipient method, but a method returning a concrete type does
// not satisfy an interface method returning age.Recipient, so the two cannot share it inside
// vaultKey; this switch is where they do. A new identity type has to appear here, in newVaultKey
// and in parseVaultKey, together.
func recipientOf(key vaultKey) (age.Recipient, error) {
	switch k := key.(type) {
	case *age.X25519Identity:
		return k.Recipient(), nil
	case *age.HybridIdentity:
		return k.Recipient(), nil
	default:
		return nil, fmt.Errorf("vault recipient of unknown key type %T: %w", key, domain.ErrVaultDecryptFailed)
	}
}

// parseVaultKey reads a vault key out of a wrap, accepting either key format.
//
// The X25519 branch is what keeps a vault that has not been migrated yet openable. It becomes
// dead code only once every vault has passed through ConvertEnvelope; deleting it before that
// bricks an unconverted vault.
func parseVaultKey(s string) (vaultKey, error) {
	if key, err := age.ParseHybridIdentity(s); err == nil {
		return key, nil
	}
	key, err := age.ParseX25519Identity(s)
	if err != nil {
		return nil, fmt.Errorf("vault unwrap parse: %w", domain.ErrVaultDecryptFailed)
	}
	return key, nil
}

// wrapVaultKey encrypts the vault key under a credential, producing one envelope wrap.
//
// This is where the master password's cost is paid, at the same scrypt work factor the whole vault
// used to be encrypted at - see the comment on SetWorkFactor in vault.go for why 18 and why it must
// not be lowered. Moving the derivation here changed which bytes it protects, never how hard it is.
func wrapVaultKey(key vaultKey, credential string) ([]byte, error) {
	recipient, err := age.NewScryptRecipient(credential)
	if err != nil {
		return nil, fmt.Errorf("vault wrap recipient: %w", err)
	}
	recipient.SetWorkFactor(scryptWorkFactor)

	var buf bytes.Buffer
	writer, err := age.Encrypt(&buf, recipient)
	if err != nil {
		return nil, fmt.Errorf("vault wrap init: %w", err)
	}
	if _, err := io.WriteString(writer, key.String()); err != nil {
		return nil, fmt.Errorf("vault wrap write: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("vault wrap close: %w", err)
	}
	return buf.Bytes(), nil
}

// unwrapVaultKey recovers the vault key from a wrap, given the credential that made it.
//
// Every failure returns domain.ErrVaultDecryptFailed with no detail about which step failed. A wrap
// that decrypts to bytes that are not an identity means the file was tampered with, not that the
// credential was close - and saying so would tell a guesser they had found a real wrap.
func unwrapVaultKey(wrapped []byte, credential string) (vaultKey, error) {
	identity, err := age.NewScryptIdentity(credential)
	if err != nil {
		return nil, fmt.Errorf("vault unwrap identity: %w", err)
	}

	reader, err := age.Decrypt(bytes.NewReader(wrapped), identity)
	if err != nil {
		return nil, fmt.Errorf("vault unwrap: %w", domain.ErrVaultDecryptFailed)
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("vault unwrap read: %w", domain.ErrVaultDecryptFailed)
	}
	return parseVaultKey(string(raw))
}

// encryptPayload encrypts vault data to every vault key the envelope still holds a wrap for.
//
// No key derivation runs here, which is the point: this is what every flush calls, and the debounced
// writer fires whenever a connection is edited. Paying 256 MiB of scrypt on each of those was
// affordable only because the old format had no choice. Each extra recipient costs one header
// stanza, not another copy of the data.
func encryptPayload(data *domain.VaultData, recipients ...age.Recipient) ([]byte, error) {
	plaintext, err := json.Marshal(data)
	if err != nil {
		return nil, fmt.Errorf("vault marshal: %w", err)
	}

	var buf bytes.Buffer
	writer, err := age.Encrypt(&buf, recipients...)
	if err != nil {
		return nil, fmt.Errorf("vault payload init: %w", err)
	}
	if _, err := writer.Write(plaintext); err != nil {
		return nil, fmt.Errorf("vault payload write: %w", err)
	}
	if err := writer.Close(); err != nil {
		return nil, fmt.Errorf("vault payload close: %w", err)
	}
	return buf.Bytes(), nil
}

// decryptPayload decrypts vault data with the vault key and applies the schema version gates.
func decryptPayload(payload []byte, key age.Identity) (*domain.VaultData, error) {
	reader, err := age.Decrypt(bytes.NewReader(payload), key)
	if err != nil {
		return nil, fmt.Errorf("vault payload decrypt: %w", domain.ErrVaultDecryptFailed)
	}
	plaintext, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("vault payload read: %w", domain.ErrVaultDecryptFailed)
	}
	return decodeVaultData(plaintext)
}
