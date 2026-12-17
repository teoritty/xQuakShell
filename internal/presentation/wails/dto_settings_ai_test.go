package wails

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"xquakshell/internal/domain"
)

// Every AI field the settings dialog is meant to edit has to arrive intact and come back to the same
// field. A struct comparison alone would not catch a pair of fields swapped in both directions, so the
// DTO is checked field by field as well.
func TestAISettingsRoundTripThroughTheDTO(t *testing.T) {
	src := domain.AppSettings{AI: domain.AISettings{
		Enabled:               true,
		Dialect:               domain.AIDialectAnthropic,
		ConfirmationMode:      domain.AIConfirmGuard,
		ChatScope:             domain.AIChatScopeAll,
		AllowNewConnections:   true,
		MCPRootEnabled:        true,
		BaseURL:               "https://gateway.example/v1",
		Model:                 "work-model",
		GuardModel:            "guard-model",
		SystemPrompt:          "prefer terser answers",
		AlwaysConfirmCommands: []string{"rm -rf*", "shutdown*"},
	}}

	dto := AppSettingsToDTO(src)
	want := []struct {
		name string
		got  any
		want any
	}{
		{"AIEnabled", dto.AIEnabled, true},
		{"AIDialect", dto.AIDialect, domain.AIDialectAnthropic},
		{"AIConfirmationMode", dto.AIConfirmationMode, domain.AIConfirmGuard},
		{"AIChatScope", dto.AIChatScope, domain.AIChatScopeAll},
		{"AIAllowNewConnections", dto.AIAllowNewConnections, true},
		{"AIMCPRootEnabled", dto.AIMCPRootEnabled, true},
		{"AIBaseURL", dto.AIBaseURL, "https://gateway.example/v1"},
		{"AIModel", dto.AIModel, "work-model"},
		{"AIGuardModel", dto.AIGuardModel, "guard-model"},
		{"AISystemPrompt", dto.AISystemPrompt, "prefer terser answers"},
		{"AIAlwaysConfirmCommands", dto.AIAlwaysConfirmCommands, []string{"rm -rf*", "shutdown*"}},
	}
	// DeepEqual rather than != : the slice-valued rows would panic an interface comparison.
	for _, f := range want {
		if !reflect.DeepEqual(f.got, f.want) {
			t.Errorf("AppSettingsDTO.%s = %v, want %v", f.name, f.got, f.want)
		}
	}
	if got := DTOToAppSettings(dto).AI; !reflect.DeepEqual(got, src.AI) {
		t.Errorf("AI section after the round-trip = %+v, want it unchanged: %+v", got, src.AI)
	}
}

// The endpoint key must be unable to travel back to the frontend. Type-by-type, no field of the
// settings DTO can hold the bytes at all, and the JSON of a DTO built while a key was configured
// never contains them — the second check is the one that would fail if someone "helpfully" echoed
// the key into a hint field.
func TestAppSettingsDTOCarriesNoKeyMaterial(t *testing.T) {
	const secret = "sk-live-supersecret-value-9f2a"

	rt := reflect.TypeFor[AppSettingsDTO]()
	for i := 0; i < rt.NumField(); i++ {
		if f := rt.Field(i); f.Type.Kind() == reflect.Slice && f.Type.Elem().Kind() == reflect.Uint8 {
			t.Errorf("AppSettingsDTO.%s is []byte; no field of this DTO may hold key material", f.Name)
		}
	}

	dto := AppSettingsToDTO(domain.AppSettings{AI: domain.AISettings{
		Enabled: true, BaseURL: "https://gateway.example/v1", Model: "m",
	}})
	dto.AIKeySet, dto.AIKeyHint = AIKeyHint([]byte(secret))
	raw, err := json.Marshal(dto)
	if err != nil {
		t.Fatalf("marshal settings DTO: %v", err)
	}
	if !dto.AIKeySet {
		t.Error("a configured key reported itself as unset")
	}
	if strings.Contains(string(raw), secret) {
		t.Errorf("the settings DTO JSON contains the endpoint key: %s", raw)
	}
}

// The hint is the only thing about the key the dialog ever sees, and for a short key "the last four
// characters" is the whole secret — so a short key gets no characters at all.
func TestAIKeyHint(t *testing.T) {
	cases := []struct {
		name     string
		key      string
		wantSet  bool
		wantHint string
	}{
		{"no key is not set", "", false, ""},
		{"a long key shows only its tail", "sk-live-supersecret-value-9f2a", true, "…9f2a"},
		{"a twelve-character key is the shortest one with a tail", "abcdef123456", true, "…3456"},
		{"a shorter key gets no characters back", "abc123", true, "••••"},
	}
	for _, tc := range cases {
		set, hint := AIKeyHint([]byte(tc.key))
		if set != tc.wantSet || hint != tc.wantHint {
			t.Errorf("%s: AIKeyHint(%q) = (%v, %q), want (%v, %q)", tc.name, tc.key, set, hint, tc.wantSet, tc.wantHint)
		}
		if tc.key != "" && strings.Contains(hint, tc.key) {
			t.Errorf("%s: the hint quotes the key itself: %q", tc.name, hint)
		}
	}
}
