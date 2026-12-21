package recovery

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"filippo.io/age"

	"xquakshell/internal/domain"
	"xquakshell/internal/infra/keys"
	"xquakshell/internal/infra/vault"
)

// hybridKeyPrefix is the bech32 prefix of an age hybrid (post-quantum) identity. The X25519
// prefix is the same string without the -PQ-, so a HasPrefix check against this constant says
// "hybrid", and anything else says pre-quantum.
const hybridKeyPrefix = "AGE-SECRET-KEY-PQ-1"

// v1Envelope mirrors the version 1 on-disk shape, so a fixture can produce a vault exactly as an
// old build wrote it: one X25519 vault key, the payload encrypted to that key alone, wraps
// carrying copies of it under each credential.
type v1Envelope struct {
	Envelope int      `json:"envelope"`
	Wraps    []v1Wrap `json:"wraps"`
	Payload  []byte   `json:"payload"`
}

type v1Wrap struct {
	Kind string `json:"kind"`
	Data []byte `json:"data"`
}

// writeEnvelopeV1Vault puts an envelope-1 vault on disk and returns the vault key string, so
// assertions can tell "still the old key" from "moved to a new one".
func writeEnvelopeV1Vault(t *testing.T, dir, password, recoveryKey string, version int) string {
	t.Helper()

	//lint:ignore SA1019 the fixture's whole job is to mint what the deprecated constructor minted:
	// envelope-1 vaults are by definition X25519-keyed, and a migration test that refuses to build
	// the old format cannot test leaving it.
	key, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatalf("mint v1 vault key: %v", err)
	}

	data := domain.NewVaultData()
	data.Version = version
	data.KnownHosts = []string{"pre-upgrade.example ssh-ed25519 AAAA"}
	plaintext, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("marshal vault data: %v", err)
	}

	payload, err := ageEncrypt(t, plaintext, key.Recipient())
	if err != nil {
		t.Fatalf("encrypt v1 payload: %v", err)
	}

	list := []v1Wrap{{Kind: "password", Data: wrapKeyForTest(t, key.String(), password)}}
	if recoveryKey != "" {
		normalized, ok := domain.NormalizeRecoveryKey(recoveryKey)
		if !ok {
			t.Fatalf("fixture recovery key is not normalizable")
		}
		list = append(list, v1Wrap{Kind: "recovery", Data: wrapKeyForTest(t, key.String(), normalized)})
	}

	raw, err := json.Marshal(v1Envelope{Envelope: 1, Wraps: list, Payload: payload})
	if err != nil {
		t.Fatalf("marshal v1 envelope: %v", err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(vault.FilePath(dir), raw, 0o600); err != nil {
		t.Fatalf("write v1 vault: %v", err)
	}
	return key.String()
}

// wrapKeyForTest produces one credential wrap the way the pre-upgrade build did. The work factor
// is pinned to the production value rather than left to the library default so the fixture can
// never drift into being cheaper than a real vault.
func wrapKeyForTest(t *testing.T, keyString, credential string) []byte {
	t.Helper()

	out, err := ageEncrypt(t, []byte(keyString), scryptRecipientForTest(t, credential))
	if err != nil {
		t.Fatalf("wrap vault key: %v", err)
	}
	return out
}

func scryptRecipientForTest(t *testing.T, credential string) age.Recipient {
	t.Helper()
	recipient, err := age.NewScryptRecipient(credential)
	if err != nil {
		t.Fatalf("scrypt recipient: %v", err)
	}
	recipient.SetWorkFactor(18)
	return recipient
}

func ageEncrypt(t *testing.T, plaintext []byte, recipients ...age.Recipient) ([]byte, error) {
	t.Helper()

	var buf bytes.Buffer
	writer, err := age.Encrypt(&buf, recipients...)
	if err != nil {
		return nil, err
	}
	if _, err := writer.Write(plaintext); err != nil {
		return nil, err
	}
	if err := writer.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// unwrapWrapKey opens one wrap of the vault on disk with the given credential and returns the
// vault-key string it holds. It goes straight to age rather than through the vault package
// because the whole point is to look at what the file says, not at what the parser accepts.
func unwrapWrapKey(t *testing.T, dir, kind, credential string) string {
	t.Helper()

	env := rawEnvelope(t, dir)
	for _, item := range wraps(t, env) {
		entry, ok := item.(map[string]any)
		if !ok || entry["kind"] != kind {
			continue
		}
		text, ok := entry["data"].(string)
		if !ok {
			t.Fatalf("wrap %s data is not base64 text: %#v", kind, entry["data"])
		}
		data, err := base64.StdEncoding.DecodeString(text)
		if err != nil {
			t.Fatalf("decode wrap %s: %v", kind, err)
		}
		identity, err := age.NewScryptIdentity(credential)
		if err != nil {
			t.Fatalf("scrypt identity: %v", err)
		}
		reader, err := age.Decrypt(bytes.NewReader(data), identity)
		if err != nil {
			t.Fatalf("open wrap %s: %v", kind, err)
		}
		raw, err := io.ReadAll(reader)
		if err != nil {
			t.Fatalf("read wrap %s: %v", kind, err)
		}
		return string(raw)
	}
	t.Fatalf("the vault has no %s wrap to unwrap", kind)
	return ""
}

func envelopeNumber(t *testing.T, dir string) float64 {
	t.Helper()
	n, ok := rawEnvelope(t, dir)["envelope"].(float64)
	if !ok {
		t.Fatalf("envelope version is not a number: %#v", rawEnvelope(t, dir)["envelope"])
	}
	return n
}

func readVaultFile(t *testing.T, dir string) []byte {
	t.Helper()
	raw, err := os.ReadFile(vault.FilePath(dir))
	if err != nil {
		t.Fatalf("read vault: %v", err)
	}
	return raw
}

func newRecoveryKeyForTest(t *testing.T) string {
	t.Helper()
	key, err := vault.NewRecoveryKey()
	if err != nil {
		t.Fatalf("mint recovery key: %v", err)
	}
	return key
}

// A vault whose only credential is the master password can cross to the post-quantum key at the
// unlock itself: the password is in hand, there is no wrap that cannot follow the key. The unlock
// must replace the key (not just relabel the file), back up the bytes it replaced, and leave the
// password working.
func TestUnlockingAnEnvelopeV1VaultRewritesItWithHybridKeys(t *testing.T) {
	dir := t.TempDir()
	const password = "the-password-from-before"

	oldKey := writeEnvelopeV1Vault(t, dir, password, "", domain.CurrentVaultVersion)
	before := readVaultFile(t, dir)

	repo := openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), password); err != nil {
		t.Fatalf("unlock an envelope-1 vault: %v", err)
	}
	repo.Lock()

	if n := envelopeNumber(t, dir); n != float64(vault.CurrentEnvelopeVersion) {
		t.Errorf("envelope after unlock = %v, want %v; the file was relabelled or not rewritten", n, vault.CurrentEnvelopeVersion)
	}

	backup, err := os.ReadFile(vault.EnvelopeBackupPath(dir))
	if err != nil {
		t.Fatalf("no envelope backup was taken: %v", err)
	}
	if string(backup) != string(before) {
		t.Error("the envelope backup is not a byte copy of the vault as it stood before the upgrade")
	}

	got := unwrapWrapKey(t, dir, "password", password)
	if !strings.HasPrefix(got, hybridKeyPrefix) {
		t.Errorf("the password wrap still holds a pre-quantum key after the upgrade: %q", got[:min(len(got), 24)])
	}
	if got == oldKey {
		t.Error("the upgraded vault reused the old key; re-wrapping without a new key changes nothing about the payload")
	}

	repo = openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), password); err != nil {
		t.Fatalf("unlock after the upgrade: %v", err)
	}
	data, err := repo.GetData()
	if err != nil {
		t.Fatalf("get data: %v", err)
	}
	if len(data.KnownHosts) != 1 || data.KnownHosts[0] != "pre-upgrade.example ssh-ed25519 AAAA" {
		t.Error("the upgrade lost the vault contents")
	}
}

// The other half of the same rule: an envelope that has a recovery wrap must NOT be upgraded by
// an unlock, because the recovery wrap cannot follow the new key without the recovery key, and
// age rightly refuses to let a hybrid payload sit beside an X25519-decryptable one. The vault
// stays version 1 - readable and writable as before - and crosses when the user rotates both
// credentials, a flow that already revokes and reissues both.
func TestAnEnvelopeV1VaultWithARecoveryKeyWaitsForACredentialRotation(t *testing.T) {
	dir := t.TempDir()
	const password = "the-password-from-before"
	const next = "the-next-password-from-now-on"

	recoveryKey := newRecoveryKeyForTest(t)
	writeEnvelopeV1Vault(t, dir, password, recoveryKey, domain.CurrentVaultVersion)

	repo := openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), password); err != nil {
		t.Fatalf("unlock with the password: %v", err)
	}
	repo.Lock()

	if n := envelopeNumber(t, dir); n != 1 {
		t.Errorf("envelope after unlock = %v, want 1; a deferred vault was upgraded and its recovery wrap was orphaned", n)
	}
	if _, err := os.Stat(vault.EnvelopeBackupPath(dir)); !os.IsNotExist(err) {
		t.Error("a deferred upgrade took a backup for bytes it did not replace")
	}

	repo = openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), domain.FormatRecoveryKey(recoveryKey)); err != nil {
		t.Errorf("the recovery key stopped working while the upgrade was deferred: %v", err)
	}
	repo.Lock()

	repo = openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), password); err != nil {
		t.Fatalf("re-unlock with the password: %v", err)
	}
	newKey, err := repo.ChangeMasterPassword(context.Background(), password, next)
	if err != nil {
		t.Fatalf("change the master password: %v", err)
	}
	repo.Lock()

	if n := envelopeNumber(t, dir); n != float64(vault.CurrentEnvelopeVersion) {
		t.Errorf("envelope after rotation = %v, want %v; the rotation did not carry the vault across", n, vault.CurrentEnvelopeVersion)
	}
	if got := unwrapWrapKey(t, dir, "recovery", mustNormalize(t, newKey)); !strings.HasPrefix(got, hybridKeyPrefix) {
		t.Errorf("the recovery wrap still holds a pre-quantum key after the rotation: %q", got[:min(len(got), 24)])
	}

	if _, err := openRepo(t, dir).UnlockWithCredential(context.Background(), password); !errors.Is(err, domain.ErrVaultDecryptFailed) {
		t.Errorf("the old password still opens the vault after a rotation: %v", err)
	}
	if _, err := openRepo(t, dir).UnlockWithCredential(context.Background(), domain.FormatRecoveryKey(recoveryKey)); !errors.Is(err, domain.ErrVaultDecryptFailed) {
		t.Errorf("the old recovery key still opens the vault after a rotation: %v", err)
	}
	if _, err := openRepo(t, dir).UnlockWithCredential(context.Background(), next); err != nil {
		t.Errorf("the new password does not open the vault after the crossing: %v", err)
	}
	if _, err := openRepo(t, dir).UnlockWithCredential(context.Background(), domain.FormatRecoveryKey(newKey)); err != nil {
		t.Errorf("the newly issued recovery key does not open the vault after the crossing: %v", err)
	}
}

// Deferral must not degrade under writes: a vault waiting for its rotation flushes normally at
// version 1, and every flush must leave the recovery wrap opening the new payload bytes. If Save
// relabelled the file to the current version while the key stayed X25519, the recovery wrap's
// payload would drift from the payload the key opens.
func TestADeferredVaultStaysConsistentThroughFlushes(t *testing.T) {
	dir := t.TempDir()
	const password = "the-password-from-before"

	recoveryKey := newRecoveryKeyForTest(t)
	writeEnvelopeV1Vault(t, dir, password, recoveryKey, domain.CurrentVaultVersion)

	repo := openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), password); err != nil {
		t.Fatalf("unlock with the password: %v", err)
	}
	if err := repo.UpdateData(context.Background(), func(d *domain.VaultData) error {
		d.KnownHosts = []string{"post-flush.example ssh-ed25519 AAAA"}
		return nil
	}); err != nil {
		t.Fatalf("write a marker: %v", err)
	}
	repo.Lock()

	if n := envelopeNumber(t, dir); n != 1 {
		t.Errorf("envelope after a flush = %v, want 1; the flush must not raise the version on its own", n)
	}

	repo = openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), domain.FormatRecoveryKey(recoveryKey)); err != nil {
		t.Fatalf("the recovery key stopped working after a flush on a deferred vault: %v", err)
	}
	data, err := repo.GetData()
	if err != nil {
		t.Fatalf("get data: %v", err)
	}
	if len(data.KnownHosts) != 1 || data.KnownHosts[0] != "post-flush.example ssh-ed25519 AAAA" {
		t.Errorf("recovery unlock after the flush opened vault data without the marker: %#v", data.KnownHosts)
	}
}

// The migration backup must be taken once: a second unlock must not file already-hybrid bytes as
// the original, and it must not try to upgrade twice.
func TestTheEnvelopeBackupIsTakenOnce(t *testing.T) {
	dir := t.TempDir()
	const password = "the-password-from-before"

	writeEnvelopeV1Vault(t, dir, password, "", domain.CurrentVaultVersion)
	before := readVaultFile(t, dir)

	repo := openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), password); err != nil {
		t.Fatalf("first unlock: %v", err)
	}
	repo.Lock()

	second := openRepo(t, dir)
	if _, err := second.UnlockWithCredential(context.Background(), password); err != nil {
		t.Fatalf("second unlock: %v", err)
	}
	second.Lock()

	backup, err := os.ReadFile(vault.EnvelopeBackupPath(dir))
	if err != nil {
		t.Fatalf("no envelope backup: %v", err)
	}
	if string(backup) != string(before) {
		t.Error("a second unlock replaced the pre-upgrade backup with upgraded bytes")
	}
	if n := envelopeNumber(t, dir); n != float64(vault.CurrentEnvelopeVersion) {
		t.Errorf("envelope after the second unlock = %v, want %v", n, vault.CurrentEnvelopeVersion)
	}
}

// A vault that needs both upgrades - an old schema inside an upgradeable envelope - must get both
// from CompleteMigration in one pass, and the schema backup already on disk is the envelope
// backup too: nothing has been written when each is taken, so they are the same bytes.
func TestASchemaAndEnvelopeUpgradeLandTogether(t *testing.T) {
	dir := t.TempDir()
	const password = "the-password-from-before"

	writeEnvelopeV1Vault(t, dir, password, "", domain.MinMigratableVaultVersion)

	repo := openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), password); !errors.Is(err, domain.ErrVaultMigrationRequired) {
		t.Fatalf("unlock an unmigrated vault: got %v, want ErrVaultMigrationRequired", err)
	}

	deps := domain.MigrationDeps{Codec: keys.NewCodec(), NewDataKey: keys.NewDataKey}
	if _, err := repo.CompleteMigration(context.Background(), password, map[string]string{}, deps); err != nil {
		t.Fatalf("complete migration: %v", err)
	}
	if n := envelopeNumber(t, dir); n != float64(vault.CurrentEnvelopeVersion) {
		t.Errorf("envelope after CompleteMigration = %v, want %v; the schema moved but the envelope did not", n, vault.CurrentEnvelopeVersion)
	}
	if got := unwrapWrapKey(t, dir, "password", password); !strings.HasPrefix(got, hybridKeyPrefix) {
		t.Errorf("the password wrap still holds a pre-quantum key after a schema migration: %q", got[:min(len(got), 24)])
	}

	if _, err := os.Stat(vault.BackupPath(dir, domain.MinMigratableVaultVersion)); err != nil {
		t.Errorf("the schema migration took no backup: %v", err)
	}
	if _, err := os.Stat(vault.EnvelopeBackupPath(dir)); !os.IsNotExist(err) {
		t.Error("the envelope upgrade took a second backup of bytes the schema backup already filed")
	}

	key, err := repo.IssueRecoveryKey(context.Background())
	if err != nil {
		t.Fatalf("issue a recovery key: %v", err)
	}
	repo.Lock()

	repo = openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), domain.FormatRecoveryKey(key)); err != nil {
		t.Errorf("the key issued after the combined migration does not open the vault: %v", err)
	}
}

// A pre-envelope vault skips the version 1 envelope entirely: Rekey builds the current one.
// Asserting the number here is what catches a legacy path that quietly converts to version 1 and
// then waits for an upgrade that no unlock will ever run on it.
func TestALegacyUpgradeWritesTheCurrentEnvelope(t *testing.T) {
	dir := t.TempDir()
	const password = "the-password-from-before"

	writeLegacyVault(t, dir, password)

	repo := openRepo(t, dir)
	if _, err := repo.UnlockWithCredential(context.Background(), password); err != nil {
		t.Fatalf("unlock a legacy vault: %v", err)
	}
	repo.Lock()

	if n := envelopeNumber(t, dir); n != float64(vault.CurrentEnvelopeVersion) {
		t.Errorf("envelope after a legacy upgrade = %v, want %v", n, vault.CurrentEnvelopeVersion)
	}
	if got := unwrapWrapKey(t, dir, "password", password); !strings.HasPrefix(got, hybridKeyPrefix) {
		t.Errorf("a legacy vault was converted with a pre-quantum key: %q", got[:min(len(got), 24)])
	}
}

func mustNormalize(t *testing.T, key string) string {
	t.Helper()
	normalized, ok := domain.NormalizeRecoveryKey(key)
	if !ok {
		t.Fatalf("recovery key is not normalizable: %q", key)
	}
	return normalized
}
