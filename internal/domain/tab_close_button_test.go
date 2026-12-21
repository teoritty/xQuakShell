package domain

import "testing"

func TestNormalizeTabCloseButton(t *testing.T) {
	cases := []struct {
		in, want, why string
	}{
		{TabCloseAlways, TabCloseAlways, "the one non-default mode must survive normalisation"},
		{TabCloseOnHover, TabCloseOnHover, "the default mode is kept as is"},
		{"", TabCloseOnHover, "a vault written before the setting existed keeps hover-only buttons"},
		{"Always", TabCloseOnHover, "matching is exact; an unknown spelling falls back to the default"},
		{"never", TabCloseOnHover, "an unknown mode must not hide the close button entirely"},
	}
	for _, c := range cases {
		if got := NormalizeTabCloseButton(c.in); got != c.want {
			t.Errorf("NormalizeTabCloseButton(%q) = %q, want %q; %s", c.in, got, c.want, c.why)
		}
	}
}
