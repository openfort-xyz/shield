package notifications

import (
	"net/mail"
	"testing"
)

// The display name is the external user ID, which a custom auth provider may
// let its users choose. It must not add or replace a recipient.
func TestAddress_NameCannotChangeRecipient(t *testing.T) {
	for _, name := range []string{"", "user-1", "evil@example.com", "a, evil@example.com", `x" <evil@example.com>, "y`, "evil@example.com>\r\nBcc: e@example.com"} {
		list, err := mail.ParseAddressList(address(name, " victim@example.com"))
		if err != nil || len(list) != 1 || list[0].Address != "victim@example.com" {
			t.Errorf("name %q gives recipients %v (err %v), want only victim@example.com", name, list, err)
		}
	}
}
