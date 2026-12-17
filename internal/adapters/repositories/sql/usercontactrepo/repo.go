package usercontactrepo

import (
	"context"

	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/usercontact"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"gorm.io/gorm"
)

type UserContact struct {
	ID             int    `gorm:"column:id;primaryKey"`
	ProjectID      string `gorm:"column:project_id"`
	ExternalUserID string `gorm:"column:external_user_id"`
	Email          string `gorm:"column:email"`
	Phone          string `gorm:"column:phone"`
}

func (UserContact) TableName() string {
	return "shld_user_contacts"
}

type repository struct {
	db *sql.Client
}

func New(db *sql.Client) repositories.UserContactRepository {
	return &repository{db: db}
}

func (r *repository) Save(ctx context.Context, c *usercontact.UserContact) error {
	return r.db.WithContext(ctx).Create(&UserContact{
		ProjectID:      c.ProjectID,
		ExternalUserID: c.ExternalUserID,
		Email:          c.Email,
		Phone:          c.Phone,
	}).Error
}

func (r *repository) ofUser(ctx context.Context, projectID, userID string) *gorm.DB {
	return r.db.WithContext(ctx).Where("project_id = ? AND external_user_id = ?", projectID, userID)
}

func (r *repository) GetByUserID(ctx context.Context, projectID, userID string) (*usercontact.UserContact, error) {
	row := &UserContact{}
	if err := r.ofUser(ctx, projectID, userID).First(row).Error; err != nil {
		return nil, sql.OrNotFound(err, domainErrors.ErrUserContactNotFound)
	}
	return &usercontact.UserContact{
		ProjectID:      row.ProjectID,
		ExternalUserID: row.ExternalUserID,
		Email:          row.Email,
		Phone:          row.Phone,
	}, nil
}

func (r *repository) DeleteByUserID(ctx context.Context, projectID, userID string) error {
	return r.ofUser(ctx, projectID, userID).Delete(&UserContact{}).Error
}
