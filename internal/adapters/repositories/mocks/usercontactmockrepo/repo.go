package usercontactmockrepo

import (
	"context"

	"github.com/openfort-xyz/shield/internal/core/domain/usercontact"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/stretchr/testify/mock"
)

type MockUserContactRepository struct {
	mock.Mock
}

var _ repositories.UserContactRepository = (*MockUserContactRepository)(nil)

func (m *MockUserContactRepository) Save(ctx context.Context, notif *usercontact.UserContact) error {
	args := m.Mock.Called(ctx, notif)
	return args.Error(0)
}

func (m *MockUserContactRepository) GetByUserID(ctx context.Context, projectID, userID string) (*usercontact.UserContact, error) {
	args := m.Mock.Called(ctx, projectID, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*usercontact.UserContact), args.Error(1)
}

func (m *MockUserContactRepository) DeleteByUserID(ctx context.Context, projectID, userID string) error {
	args := m.Mock.Called(ctx, projectID, userID)
	return args.Error(0)
}
