package notifications

const (
	EmailNotificationType = "Email"
	SMSNotificationType   = "SMS"
)

type Notification struct {
	ProjectID      string
	ExternalUserID string
	NotifType      string
	Price          float32
}
