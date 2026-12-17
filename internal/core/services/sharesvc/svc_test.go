package sharesvc

import (
	"context"
	"errors"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"testing"

	"github.com/google/uuid"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/mocks/keychainmockrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/mocks/sharemockrepo"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/keychain"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/random"
	"github.com/stretchr/testify/mock"
)

func TestCreateShare(t *testing.T) {
	mockShareRepo := new(sharemockrepo.MockShareRepository)
	mockKeychainRepo := new(keychainmockrepo.MockKeychainRepository)

	svc := New(mockShareRepo, mockKeychainRepo)

	ctx := context.Background()
	testUserID := "test-user"
	testData := "test-data"
	testKeychainID := uuid.NewString()
	testReference := "test-reference"

	testKeychain := &keychain.Keychain{
		ID:     testKeychainID,
		UserID: testUserID,
	}

	testShare := share.Share{
		UserID: testUserID,
		Secret: testData,
	}

	testShareWithoutKeychain := share.Share{
		UserID: testUserID,
		Secret: testData,
	}

	testShareWithKeychain := share.Share{
		UserID:     testUserID,
		Secret:     testData,
		KeychainID: &testKeychainID,
		Reference:  &testReference,
	}

	testEncryptionShare := share.Share{
		UserID:  testUserID,
		Secret:  testData,
		Entropy: share.EntropyProject,
	}

	key, err := random.GenerateRandomString(32)
	if err != nil {
		t.Fatalf("Failed to generate random string: %v", err)
	}

	storedPart, projectPart, err := project.SplitKey(key)
	if err != nil {
		t.Fatalf("failed to generate encryption key: %v", err)
	}

	encryptionKey, err := project.ReconstructKey(storedPart, projectPart)
	if err != nil {
		t.Fatalf("failed to reconstruct encryption key: %v", err)
	}

	// Test cases
	tc := []struct {
		name    string
		share   share.Share
		key     string
		wantErr bool
		err     error
		mock    func()
	}{
		{
			name:    "success - without keychain",
			wantErr: false,
			share:   testShare,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				mockKeychainRepo.On("GetByUserID", mock.Anything, testUserID).Return(testKeychain, nil)
				mockShareRepo.On("Create", mock.Anything, mock.AnythingOfType("*share.Share")).Return(nil)
			},
		},
		{
			name:    "success - with keychain",
			wantErr: false,
			share:   testShareWithKeychain,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				mockKeychainRepo.On("Get", mock.Anything, testKeychainID).Return(testKeychain, nil)
				mockShareRepo.On("Create", mock.Anything, mock.AnythingOfType("*share.Share")).Return(nil)
			},
		},
		{
			name:    "success - keychain creation required",
			wantErr: false,
			share:   testShareWithoutKeychain,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				mockKeychainRepo.On("GetByUserID", mock.Anything, testUserID).Return(nil, domainErrors.ErrKeychainNotFound)
				mockKeychainRepo.On("Create", mock.Anything, mock.AnythingOfType("*keychain.Keychain")).Return(nil).Run(func(args mock.Arguments) {
					kc := args.Get(1).(*keychain.Keychain)
					if kc.UserID != testUserID {
						t.Errorf("Expected keychain UserID %s, got %s", testUserID, kc.UserID)
					}
				})
				mockShareRepo.On("Create", mock.Anything, mock.AnythingOfType("*share.Share")).Return(nil)
			},
		},
		{
			name:    "encryption success",
			share:   testEncryptionShare,
			wantErr: false,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				mockKeychainRepo.On("GetByUserID", mock.Anything, testUserID).Return(testKeychain, nil)
				mockShareRepo.On("Create", mock.Anything, mock.AnythingOfType("*share.Share")).Return(nil)
			},
			key: encryptionKey,
		},
		{
			name:    "encryption part required",
			wantErr: true,
			share:   testEncryptionShare,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				mockKeychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)
			},
			err: domainErrors.ErrEncryptionPartRequired,
		},
		{
			name:    "encryption error",
			wantErr: true,
			share:   testEncryptionShare,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				mockKeychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)

			},
			key: "invalid-key",
		},
		{
			name:    "share already exists",
			wantErr: true,
			share:   testShare,
			err:     domainErrors.ErrShareAlreadyExists,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				mockKeychainRepo.On("GetByUserID", mock.Anything, testUserID).Return(testKeychain, nil)
				mockShareRepo.On("Create", mock.Anything, mock.AnythingOfType("*share.Share")).Return(domainErrors.ErrShareAlreadyExists)
			},
		},
		{
			name:    "keychain validation error - wrong user",
			wantErr: true,
			share:   testShareWithKeychain,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				wrongUserKeychain := &keychain.Keychain{
					ID:     testKeychainID,
					UserID: "different-user-id",
				}
				mockKeychainRepo.On("Get", mock.Anything, testKeychainID).Return(wrongUserKeychain, nil)
				mockKeychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)

			},
			err: domainErrors.ErrKeychainNotFound,
		},
		{
			name:    "repository error on keychain get",
			wantErr: true,
			share:   testShareWithKeychain,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				mockKeychainRepo.On("Get", mock.Anything, testKeychainID).Return(nil, errors.New("repository error"))
				mockKeychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)

			},
		},
		{
			name:    "repository error on keychain create",
			wantErr: true,
			share:   testShare,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				mockKeychainRepo.On("GetByUserID", mock.Anything, testUserID).Return(nil, domainErrors.ErrKeychainNotFound)
				mockKeychainRepo.On("Create", mock.Anything, mock.AnythingOfType("*keychain.Keychain")).Return(errors.New("repository error"))
			},
		},
		{
			name:    "repository error on share create",
			wantErr: true,
			share:   testShare,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockKeychainRepo.ExpectedCalls = nil
				mockShareRepo.On("Create", mock.Anything, mock.AnythingOfType("*share.Share")).Return(errors.New("repository error"))
				mockKeychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)

			},
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			tt.mock()
			shr := tt.share
			if tt.key != "" {
				shr.EncryptionGuard = &share.EncryptionGuard{Key: tt.key}
			}
			err := svc.Create(ctx, &shr)
			if (err != nil) != tt.wantErr {
				t.Errorf("Create() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.err != nil && !errors.Is(err, tt.err) {
				t.Errorf("Create() error = %v, expected error %v", err, tt.err)
			}
		})
	}
}

func TestFindShare(t *testing.T) {
	mockShareRepo := new(sharemockrepo.MockShareRepository)
	mockKeychainRepo := new(keychainmockrepo.MockKeychainRepository)

	svc := New(mockShareRepo, mockKeychainRepo)

	testUserID, testProjectID := "test-user", "test-project"
	ctx := contexter.WithProjectID(context.Background(), testProjectID)
	testReference := "test-reference"

	testShare := &share.Share{
		UserID: testUserID,
		Secret: "test-secret",
	}

	tc := []struct {
		name      string
		reference *string
		wantErr   bool
		err       error
		expected  *share.Share
		mock      func()
	}{
		{
			name:     "share from before keychains, whatever its reference",
			expected: testShare,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockShareRepo.On("GetByUserID", mock.Anything, testUserID).Return(testShare, nil)
			},
		},
		{
			name:     "default share",
			expected: testShare,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockShareRepo.On("GetByUserID", mock.Anything, testUserID).Return(nil, domainErrors.ErrShareNotFound)
				mockShareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, share.DefaultReference, testProjectID, testUserID).Return(testShare, nil)
			},
		},
		{
			name:      "custom reference",
			reference: &testReference,
			expected:  testShare,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockShareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, testReference, testProjectID, testUserID).Return(testShare, nil)
			},
		},
		{
			name:    "share not found",
			wantErr: true,
			err:     domainErrors.ErrShareNotFound,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockShareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
				mockShareRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
			},
		},
		{
			name:    "repository error",
			wantErr: true,
			mock: func() {
				mockShareRepo.ExpectedCalls = nil
				mockShareRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(nil, errors.New("repository error"))
			},
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			tt.mock()
			result, err := svc.Find(ctx, testUserID, tt.reference)
			if (err != nil) != tt.wantErr {
				t.Errorf("Find() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.err != nil && !errors.Is(err, tt.err) {
				t.Errorf("Find() error = %v, expected error %v", err, tt.err)
			}
			if !tt.wantErr && result != tt.expected {
				t.Errorf("Find() got = %v, want %v", result, tt.expected)
			}
		})
	}
}
