package validation

import "testing"

func TestIsValidPhoneNumber(t *testing.T) {
	for phone, want := range map[string]bool{
		"+34600123456":              true,
		"+1 (415) 555-0100":         true,
		"4155550100":                true,
		"12345":                     false,
		"":                          false,
		"+3725012345,37251234":      false, // two recipients for the SMS provider
		"+48123456789;600":          false,
		"+48123456789\n":            false,
		"call me at +48123456789 !": false,
	} {
		if got := IsValidPhoneNumber(phone); got != want {
			t.Errorf("IsValidPhoneNumber(%q) = %v, want %v", phone, got, want)
		}
	}
}
