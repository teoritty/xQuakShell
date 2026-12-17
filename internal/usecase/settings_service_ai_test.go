package usecase

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"xquakshell/internal/domain"
)

// aiTestVault is the settings tests' shape of a vault: the port is embedded so only the calls this
// service actually makes are real, and the master-password check is counted rather than merely
// answered, because the assertion that matters in the unchanged-mode case is that it was never
// reached at all.
type aiTestVault struct {
	domain.VaultRepository
	data       *domain.VaultData
	verifyErr  error
	verifyHits int
}

func newAITestVault(ai domain.AISettings) *aiTestVault {
	data := domain.NewVaultData()
	data.Settings.AI = ai
	return &aiTestVault{data: data}
}

func (v *aiTestVault) GetData() (*domain.VaultData, error) { return v.data, nil }

func (v *aiTestVault) UpdateData(_ context.Context, mutate func(*domain.VaultData) error) error {
	return mutate(v.data)
}

func (v *aiTestVault) VerifyMasterPassword(context.Context, string) error {
	v.verifyHits++
	return v.verifyErr
}

func (v *aiTestVault) storedAI() domain.AISettings { return v.data.Settings.AI }

// A weaker confirmation mode is the setting an injection wants changed, so the change has to cost
// the master password, and a refused re-auth must leave the vault exactly as it was: the user who
// typed the wrong password needs to see that nothing happened.
func TestSaveAISettingsWeakensOnlyWithTheMasterPassword(t *testing.T) {
	cases := []struct {
		name       string
		from, to   string
		verifyErr  error
		wantStored string
		wantErr    bool
		wantAsks   int
	}{
		{
			name:       "strict to bypass with a wrong password is refused and nothing changes",
			from:       domain.AIConfirmStrict,
			to:         domain.AIConfirmBypass,
			verifyErr:  domain.ErrVaultDecryptFailed,
			wantStored: domain.AIConfirmStrict,
			wantErr:    true,
			wantAsks:   1,
		},
		{
			name:       "strict to bypass with the right password lands",
			from:       domain.AIConfirmStrict,
			to:         domain.AIConfirmBypass,
			wantStored: domain.AIConfirmBypass,
			wantAsks:   1,
		},
		{
			name:       "strict to guard is a weakening too",
			from:       domain.AIConfirmStrict,
			to:         domain.AIConfirmGuard,
			verifyErr:  domain.ErrVaultDecryptFailed,
			wantStored: domain.AIConfirmStrict,
			wantErr:    true,
			wantAsks:   1,
		},
	}
	for _, tc := range cases {
		vault := newAITestVault(domain.AISettings{Enabled: true, ConfirmationMode: tc.from})
		vault.verifyErr = tc.verifyErr
		svc := NewSettingsService(vault, nil, nil)

		err := svc.SaveAISettings(context.Background(), domain.AISettings{Enabled: true, ConfirmationMode: tc.to}, "hunter2")
		if tc.wantErr && !errors.Is(err, domain.ErrAIReauthRequired) {
			t.Errorf("%s: err = %v, want domain.ErrAIReauthRequired", tc.name, err)
		}
		if !tc.wantErr && err != nil {
			t.Errorf("%s: save failed: %v", tc.name, err)
		}
		if got := vault.storedAI().ConfirmationMode; got != tc.wantStored {
			t.Errorf("%s: stored confirmation mode = %q, want %q", tc.name, got, tc.wantStored)
		}
		if vault.verifyHits != tc.wantAsks {
			t.Errorf("%s: master password checked %d times, want %d", tc.name, vault.verifyHits, tc.wantAsks)
		}
	}
}

// The receiver of WeakensConfirmation is the new settings and the argument is the stored ones.
// Inverting that call compiles, passes a naive happy-path test, and silently demands the password for
// every upgrade while letting every downgrade through, so both directions are asserted here: an
// upgrade or a restatement must never reach the password check.
func TestSaveAISettingsNeverAsksForThePasswordToTighten(t *testing.T) {
	cases := []struct {
		name       string
		from, to   string
		wantStored string
	}{
		{"bypass up to strict", domain.AIConfirmBypass, domain.AIConfirmStrict, domain.AIConfirmStrict},
		{"bypass up to guard", domain.AIConfirmBypass, domain.AIConfirmGuard, domain.AIConfirmGuard},
		{"guard up to strict", domain.AIConfirmGuard, domain.AIConfirmStrict, domain.AIConfirmStrict},
		{"strict restated", domain.AIConfirmStrict, domain.AIConfirmStrict, domain.AIConfirmStrict},
	}
	for _, tc := range cases {
		vault := newAITestVault(domain.AISettings{Enabled: true, ConfirmationMode: tc.from})
		vault.verifyErr = errors.New("any password would be wrong here")
		svc := NewSettingsService(vault, nil, nil)

		if err := svc.SaveAISettings(context.Background(), domain.AISettings{Enabled: true, ConfirmationMode: tc.to}, ""); err != nil {
			t.Errorf("%s: tightening must not need a password, got %v", tc.name, err)
		}
		if vault.verifyHits != 0 {
			t.Errorf("%s: the master password was checked %d times to tighten the policy", tc.name, vault.verifyHits)
		}
		if got := vault.storedAI().ConfirmationMode; got != tc.wantStored {
			t.Errorf("%s: stored confirmation mode = %q, want %q", tc.name, got, tc.wantStored)
		}
	}
}

// An unrecognised mode arriving over the bridge must not be stored: the broker's policy switch reads
// this field, and a value it has no arm for is judged by its default branch.
func TestSaveAISettingsStoresANormalizedSection(t *testing.T) {
	vault := newAITestVault(domain.AISettings{})
	svc := NewSettingsService(vault, nil, nil)

	in := domain.AISettings{Enabled: true, ConfirmationMode: "zoo", ChatScope: "everything", Dialect: "zoo"}
	if err := svc.SaveAISettings(context.Background(), in, ""); err != nil {
		t.Fatalf("save AI settings: %v", err)
	}
	got := vault.storedAI()
	if got.ConfirmationMode != domain.AIConfirmStrict || got.ChatScope != domain.AIChatScopeCurrent || got.Dialect != domain.AIDialectOpenAI {
		t.Errorf("stored AI enums = mode %q scope %q dialect %q, want the safe fallbacks strict/currentSession/openai",
			got.ConfirmationMode, got.ChatScope, got.Dialect)
	}
}

// The key and the settings are stored apart on purpose, and AICreds is where they meet again: it is
// the only way the model client gets an endpoint it can dial, so both halves have to arrive.
func TestSetAIKeyAndAICredsCarryKeyAndEndpoint(t *testing.T) {
	vault := newAITestVault(domain.AISettings{
		Enabled: true,
		Dialect: domain.AIDialectAnthropic,
		BaseURL: "https://gateway.example/v1",
		Model:   "work-model",
	})
	svc := NewSettingsService(vault, nil, nil)

	if err := svc.SetAIKey(context.Background(), "sk-live-secret-tail"); err != nil {
		t.Fatalf("set AI key: %v", err)
	}
	creds, err := svc.AICreds()
	if err != nil {
		t.Fatalf("AI creds: %v", err)
	}
	if creds.APIKey != "sk-live-secret-tail" {
		t.Errorf("API key = %q, want the one that was stored", creds.APIKey)
	}
	if creds.Dialect != domain.AIDialectAnthropic || creds.Model != "work-model" || creds.BaseURL != "https://gateway.example/v1" {
		t.Errorf("creds endpoint = %+v, want dialect/model/base URL from the stored settings", creds)
	}
}

// An endpoint with no key cannot be dialed, and the reason has to name the missing thing: the chat
// panel relays this text, and "AI operations are disabled" would send the user to the wrong setting.
func TestAICredsWithoutAKeyNamesTheMissingKey(t *testing.T) {
	vault := newAITestVault(domain.AISettings{Enabled: true, Dialect: domain.AIDialectOpenAI, Model: "m"})
	svc := NewSettingsService(vault, nil, nil)

	creds, err := svc.AICreds()
	if err == nil {
		t.Fatalf("creds returned without a key: %+v", creds)
	}
	if !strings.Contains(err.Error(), "no API key") {
		t.Errorf("error = %q, want it to name the missing API key", err.Error())
	}
	if !errors.Is(err, domain.ErrAINotEnabled) {
		t.Errorf("error = %v, want it to wrap domain.ErrAINotEnabled so one check covers \"AI cannot run right now\"", err)
	}
}

// Clearing is what an empty submission means, and it has to be a clearing rather than a no-op: a
// stale key left behind after the user pressed save on an empty field is a credential the user
// believes they deleted.
func TestSetAIKeyWithEmptyStringClears(t *testing.T) {
	vault := newAITestVault(domain.AISettings{Enabled: true})
	svc := NewSettingsService(vault, nil, nil)

	if err := svc.SetAIKey(context.Background(), "sk-live-secret-tail"); err != nil {
		t.Fatalf("set AI key: %v", err)
	}
	if err := svc.SetAIKey(context.Background(), ""); err != nil {
		t.Fatalf("clear AI key: %v", err)
	}
	if len(vault.data.AIKey) != 0 {
		t.Errorf("stored AI key = %q, want it gone", vault.data.AIKey)
	}
	if _, err := svc.AICreds(); err == nil {
		t.Error("creds succeeded after the key was cleared")
	}
}

// The key lives in the vault document, never in a settings struct: AppSettings crosses the Wails
// bridge inside AppSettingsDTO, so a credential field added here would round-trip to the frontend.
// The names are what a future convenience would add, so the names are what is checked.
func TestAISettingsStructCarriesNoCredential(t *testing.T) {
	for _, banned := range []string{"key", "secret", "password", "token", "credential"} {
		rt := reflect.TypeFor[domain.AISettings]()
		for i := 0; i < rt.NumField(); i++ {
			f := rt.Field(i)
			tag := strings.Split(f.Tag.Get("json"), ",")[0]
			if strings.Contains(strings.ToLower(f.Name), banned) || strings.Contains(strings.ToLower(tag), banned) {
				t.Errorf("AISettings.%s (json %q) looks like it holds a credential; AISettings is the part that travels to the frontend", f.Name, tag)
			}
		}
	}
}

// The generic settings save has no master-password parameter, so it must not be able to write this
// section at all: otherwise lowering the confirmation policy is one DTO field away, with no re-auth
// anywhere in the call. It also must not erase the section, which the dialog cannot fully describe.
func TestSaveSettingsLeavesTheAISectionAlone(t *testing.T) {
	vault := newAITestVault(domain.AISettings{Enabled: true, ConfirmationMode: domain.AIConfirmBypass, Model: "kept-model"})
	svc := NewSettingsService(vault, nil, nil)

	fromDialog := domain.AppSettings{Theme: "light", AI: domain.AISettings{ConfirmationMode: domain.AIConfirmStrict}}
	if err := svc.SaveSettings(context.Background(), fromDialog); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	got := vault.storedAI()
	if got.ConfirmationMode != domain.AIConfirmBypass {
		t.Errorf("stored confirmation mode = %q after a generic settings save, want %q: the generic save has no re-auth path", got.ConfirmationMode, domain.AIConfirmBypass)
	}
	if got.Model != "kept-model" || !got.Enabled {
		t.Errorf("the AI section was erased by an unrelated settings save: %+v", got)
	}
	if vault.data.Settings.Theme != "light" {
		t.Errorf("the dialog's own change did not land: theme = %q", vault.data.Settings.Theme)
	}
}

// Two paths produce the settings a vault may have: a fresh vault's defaults, and the normalization of
// whatever was stored. Both must land on the same safe AI shape, or a vault that predates the feature
// reaches the broker through a different path than one the dialog wrote.
func TestAISectionDefaultsInBothPaths(t *testing.T) {
	if got := defaultAppSettings().AI; !reflect.DeepEqual(got, domain.DefaultAISettings()) {
		t.Errorf("defaultAppSettings().AI = %+v, want domain.DefaultAISettings()", got)
	}
	if got := normalizeSettings(domain.AppSettings{}).AI; !reflect.DeepEqual(got, domain.DefaultAISettings()) {
		t.Errorf("normalizeSettings on an absent AI section = %+v, want domain.DefaultAISettings()", got)
	}
}
