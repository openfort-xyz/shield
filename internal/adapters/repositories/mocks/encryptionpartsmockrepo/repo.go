package encryptionpartsmockrepo

import (
	"context"
	"time"

	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/stretchr/testify/mock"
)

type MockEncryptionPartsRepository struct {
	mock.Mock
}

var _ repositories.EncryptionPartsRepository = (*MockEncryptionPartsRepository)(nil)

func (m *MockEncryptionPartsRepository) Get(ctx context.Context, sessionID string) (string, error) {
	args := m.Called(ctx, sessionID)
	return args.String(0), args.Error(1)
}

func (m *MockEncryptionPartsRepository) Set(ctx context.Context, sessionID, part string, _ time.Duration) error {
	return m.Called(ctx, sessionID, part).Error(0)
}

func (m *MockEncryptionPartsRepository) Delete(ctx context.Context, sessionID string) error {
	return m.Called(ctx, sessionID).Error(0)
}
