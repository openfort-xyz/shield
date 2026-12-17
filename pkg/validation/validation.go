package validation

import "regexp"

var (
	emailPattern = regexp.MustCompile(`^\s*[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}\s*$`)
	phoneChars   = regexp.MustCompile(`^[0-9+ ().\-]+$`)
	phoneFormat  = regexp.MustCompile(`[ ().\-]`)
	phonePattern = regexp.MustCompile(`^(\+\d{1,3})?\d{10,15}$`)
)

func IsValidEmail(email string) bool {
	return emailPattern.MatchString(email)
}

// IsValidPhoneNumber accepts an international (+1234567890) or domestic (10+
// digits) number with common formatting. Any other character is refused: the
// SMS provider takes several recipients separated by commas.
func IsValidPhoneNumber(phone string) bool {
	return phoneChars.MatchString(phone) && phonePattern.MatchString(phoneFormat.ReplaceAllString(phone, ""))
}
