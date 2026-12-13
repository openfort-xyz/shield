package repositories

import (
	"context"

	"github.com/openfort-xyz/shield/internal/core/domain/usercontact"
)

type UserContactRepository interface {
	Save(ctx context.Context, project *usercontact.UserContact) error
	GetByUserID(ctx context.Context, projectID, userID string) (*usercontact.UserContact, error)
	DeleteByUserID(ctx context.Context, projectID, userID string) error
}
