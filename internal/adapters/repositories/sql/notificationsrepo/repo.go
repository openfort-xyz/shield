package notificationsrepo

import (
	"context"
	"time"

	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql"
	"github.com/openfort-xyz/shield/internal/core/domain/notifications"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
)

type Notification struct {
	ID             int       `gorm:"column:id;primaryKey"`
	ProjectID      string    `gorm:"column:project_id"`
	ExternalUserID string    `gorm:"column:external_user_id"`
	NotifType      string    `gorm:"column:notif_type"`
	Price          float32   `gorm:"column:price"`
	SentAt         time.Time `gorm:"column:sent_at;autoCreateTime"`
}

func (Notification) TableName() string {
	return "shld_notifications"
}

type repository struct {
	db *sql.Client
}

func New(db *sql.Client) repositories.NotificationsRepository {
	return &repository{db: db}
}

func (r *repository) Save(ctx context.Context, n *notifications.Notification) error {
	return r.db.WithContext(ctx).Create(&Notification{
		ProjectID:      n.ProjectID,
		ExternalUserID: n.ExternalUserID,
		NotifType:      n.NotifType,
		Price:          n.Price,
	}).Error
}
