package domain

// Values of AppSettings.TabCloseButton: when a tab draws its close button.
const (
	// TabCloseOnHover reveals the button only under the pointer. It is the default because it is
	// what every install did before the setting existed, so an upgrade changes nothing on screen.
	TabCloseOnHover = "hover"
	// TabCloseAlways draws the button on every tab, for users who close tabs often or whose pointer
	// never hovers - a touch screen has no hover state at all.
	TabCloseAlways = "always"
)

// NormalizeTabCloseButton maps any value other than a known mode to TabCloseOnHover.
//
// The field is omitted from a vault written before it existed, and the Wails bridge accepts any
// string, so the empty value and garbage both have to land on the behaviour the user already had.
func NormalizeTabCloseButton(mode string) string {
	if mode == TabCloseAlways {
		return TabCloseAlways
	}
	return TabCloseOnHover
}
