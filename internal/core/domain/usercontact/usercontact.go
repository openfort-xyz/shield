package usercontact

// UserContact is the contact a project's user receives OTPs at. Email and
// Phone are hashes; one of them is empty.
type UserContact struct {
	ProjectID      string
	ExternalUserID string
	Email          string
	Phone          string
}
