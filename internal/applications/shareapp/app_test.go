package shareapp

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/openfort-xyz/shield/pkg/cypher"
	"testing"

	"github.com/google/uuid"
	"github.com/openfort-xyz/shield/internal/adapters/encryption"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/mocks/encryptionpartsmockrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/mocks/keychainmockrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/mocks/projectmockrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/mocks/sharemockrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/mocks/usermockedrepo"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/keychain"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
	"github.com/openfort-xyz/shield/internal/core/services/sharesvc"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/random"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

func TestShareApplication_GetShare(t *testing.T) {
	ctx := contexter.WithProjectID(context.Background(), "project_id")
	ctx = contexter.WithUserID(ctx, "user_id")
	ctx = contexter.WithExternalUserID(ctx, "userID")
	ctx = contexter.WithProviderID(ctx, "provider_id")
	userRepo := new(usermockedrepo.MockUserRepository)
	shareRepo := new(sharemockrepo.MockShareRepository)
	projectRepo := new(projectmockrepo.MockProjectRepository)
	encryptionPartsRepo := new(encryptionpartsmockrepo.MockEncryptionPartsRepository)
	encryptionFactory := encryption.NewEncryptionFactory(encryptionPartsRepo, projectRepo)
	keychainRepo := new(keychainmockrepo.MockKeychainRepository)
	shareSvc := sharesvc.New(shareRepo, keychainRepo)
	app := New(shareSvc, shareRepo, projectRepo, userRepo, encryptionFactory)
	key, err := random.GenerateRandomString(32)
	if err != nil {
		t.Fatalf("%s", key)
	}

	storedPart, projectPart, err := project.SplitKey(key)
	if err != nil {
		t.Fatalf("failed to generate encryption key: %v", err)
	}

	otherKey, err := random.GenerateRandomString(32)
	if err != nil {
		t.Fatalf("%s", otherKey)
	}
	_, otherProjectPart, err := project.SplitKey(otherKey)
	if err != nil {
		t.Fatalf("failed to generate other encryption key: %v", err)
	}

	storedProjectPart := share.EncryptionPart{
		ProviderID:  "provider_id",
		EncPart:     string(projectPart),
		ProjectID:   "project_id",
		UserID:      "userID",
		OTPVerified: false,
	}
	storedProjectPartBytesWithoutOTP, err := json.Marshal(storedProjectPart)
	if err != nil {
		t.Fatalf("failed to marshal project part: %v", err)
	}

	storedProjectPart = share.EncryptionPart{
		ProviderID:  "provider_id",
		EncPart:     string(projectPart),
		ProjectID:   "project_id",
		UserID:      "userID",
		OTPVerified: true,
	}
	storedProjectPartBytesWithOTP, err := json.Marshal(storedProjectPart)
	if err != nil {
		t.Fatalf("failed to marshal project part: %v", err)
	}

	encryptedSecret, err := cypher.Encrypt("secret", key)
	if err != nil {
		t.Fatalf("failed to cypher secret: %v", err)
	}

	plainShare := &share.Share{
		Secret:  "secret",
		Entropy: share.EntropyNone,
	}
	encryptedShare := &share.Share{
		Secret:  encryptedSecret,
		Entropy: share.EntropyProject,
	}
	decryptedShare := &share.Share{
		Secret:  "secret",
		Entropy: share.EntropyProject,
	}

	testKeychainID := uuid.NewString()
	testKeychain := &keychain.Keychain{
		ID:     testKeychainID,
		UserID: "user_id",
	}

	projectWithoutRequiredOTP := &project.Project{
		ID:             "project_id",
		Name:           "test",
		APIKey:         "API_K",
		APISecret:      "API_K",
		EncryptionPart: "part",
		Enable2FA:      false,
	}

	projectWithRequiredOTP := &project.Project{
		ID:        "project_id",
		Name:      "test",
		APIKey:    "API_K",
		APISecret: "API_K",
		Enable2FA: true,
	}

	tc := []struct {
		name    string
		opts    []Option
		wantErr error
		want    *share.Share
		project *project.Project
		mock    func()
	}{
		{
			name:    "success",
			wantErr: nil,
			want:    plainShare,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(plainShare, nil)
			},
		},
		{
			name:    "encrypted success",
			wantErr: nil,
			want:    decryptedShare,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			// this case is successful because OTP is required only for encrypted sessions
			name:    "raw part rejected in OTP required project",
			wantErr: domainErrors.ErrOTPVerificationRequired,
			want:    nil,
			project: projectWithRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "encrypted success with session",
			wantErr: nil,
			want:    decryptedShare,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				encryptionPartsRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				encryptionPartsRepo.On("Get", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(string(storedProjectPartBytesWithoutOTP), nil)
				encryptionPartsRepo.On("Delete", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)

			},
			opts: []Option{
				WithEncryptionSession("sessionID"),
			},
		},
		{
			name:    "project requires OTP success",
			wantErr: nil,
			want:    decryptedShare,
			project: projectWithRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				encryptionPartsRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				encryptionPartsRepo.On("Get", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(string(storedProjectPartBytesWithOTP), nil)
				encryptionPartsRepo.On("Set", mock.Anything, "recovery-change:sessionID", mock.Anything).Return(nil)
				encryptionPartsRepo.On("Delete", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)

			},
			opts: []Option{
				WithEncryptionSession("sessionID"),
			},
		},
		{
			name:    "project requires OTP failed",
			wantErr: domainErrors.ErrOTPVerificationRequired,
			want:    nil,
			project: projectWithRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				encryptionPartsRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				encryptionPartsRepo.On("Get", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(string(storedProjectPartBytesWithoutOTP), nil)
				encryptionPartsRepo.On("Delete", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)

			},
			opts: []Option{
				WithEncryptionSession("sessionID"),
			},
		},
		{
			name:    "encryption part required",
			wantErr: domainErrors.ErrEncryptionPartRequired,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
			},
		},
		{
			name:    "encryption not configured",
			wantErr: domainErrors.ErrEncryptionPartNotFound,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(nil, domainErrors.ErrEncryptionPartNotFound)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)

			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "invalid encryption part",
			wantErr: domainErrors.ErrInvalidEncryptionPart,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart("invalid-key"),
			},
		},
		{
			name:    "well-formed encryption part from another key",
			wantErr: domainErrors.ErrInvalidEncryptionPart,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(otherProjectPart)),
			},
		},
		{
			name:    "decryption error",
			wantErr: domainErrors.ErrInternal,
			project: projectWithoutRequiredOTP,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(decryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "share not found",
			wantErr: domainErrors.ErrShareNotFound,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, share.DefaultReference, "project_id", "user_id").Return(nil, domainErrors.ErrShareNotFound)
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(nil, domainErrors.ErrShareNotFound)
				shareRepo.On("GetByReferenceAndKeychain", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
				keychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)
			},
		},
		{
			name:    "get share repository error",
			wantErr: domainErrors.ErrInternal,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(nil, errors.New("repository error"))
			},
		},
		{
			name:    "get encryption part repository error",
			wantErr: domainErrors.ErrInternal,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(nil, errors.New("repository error"))
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "encryption part not found",
			wantErr: domainErrors.ErrEncryptionPartNotFound,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(nil, domainErrors.ErrEncryptionPartNotFound)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			tt.mock()
			if tt.project != nil {
				projectRepo.On("Get", mock.Anything, "project_id").Return(tt.project, nil)
			}
			ass := assert.New(t)
			s, err := app.GetShare(ctx, tt.opts...)
			ass.Equal(tt.wantErr, domainErrors.Public(err))
			ass.Equal(tt.want, s)
		})
	}
}

func TestShareApplication_GetShareByReference(t *testing.T) {
	ctx := contexter.WithProjectID(context.Background(), "project_id")
	ctx = contexter.WithUserID(ctx, "user_id")
	ctx = contexter.WithExternalUserID(ctx, "userID")
	ctx = contexter.WithProviderID(ctx, "provider_id")
	userRepo := new(usermockedrepo.MockUserRepository)
	shareRepo := new(sharemockrepo.MockShareRepository)
	projectRepo := new(projectmockrepo.MockProjectRepository)
	encryptionPartsRepo := new(encryptionpartsmockrepo.MockEncryptionPartsRepository)
	encryptionFactory := encryption.NewEncryptionFactory(encryptionPartsRepo, projectRepo)
	keychainRepo := new(keychainmockrepo.MockKeychainRepository)
	shareSvc := sharesvc.New(shareRepo, keychainRepo)
	app := New(shareSvc, shareRepo, projectRepo, userRepo, encryptionFactory)
	key, err := random.GenerateRandomString(32)
	if err != nil {
		t.Fatalf("%s", key)
	}

	storedPart, projectPart, err := project.SplitKey(key)
	if err != nil {
		t.Fatalf("failed to generate encryption key: %v", err)
	}

	otherKey, err := random.GenerateRandomString(32)
	if err != nil {
		t.Fatalf("%s", otherKey)
	}
	_, otherProjectPart, err := project.SplitKey(otherKey)
	if err != nil {
		t.Fatalf("failed to generate other encryption key: %v", err)
	}

	storedProjectPart := share.EncryptionPart{
		ProviderID:  "provider_id",
		EncPart:     string(projectPart),
		ProjectID:   "project_id",
		UserID:      "userID",
		OTPVerified: false,
	}
	storedProjectPartBytesWithoutOTP, err := json.Marshal(storedProjectPart)
	if err != nil {
		t.Fatalf("failed to marshal project part: %v", err)
	}

	storedProjectPart = share.EncryptionPart{
		ProviderID:  "provider_id",
		EncPart:     string(projectPart),
		ProjectID:   "project_id",
		UserID:      "userID",
		OTPVerified: true,
	}
	storedProjectPartBytesWithOTP, err := json.Marshal(storedProjectPart)
	if err != nil {
		t.Fatalf("failed to marshal project part: %v", err)
	}

	encryptedSecret, err := cypher.Encrypt("secret", key)
	if err != nil {
		t.Fatalf("failed to cypher secret: %v", err)
	}

	userID := "user_id"

	plainShare := &share.Share{
		Secret:  "secret",
		Entropy: share.EntropyNone,
		UserID:  userID,
	}
	encryptedShare := &share.Share{
		Secret:  encryptedSecret,
		Entropy: share.EntropyProject,
		UserID:  userID,
	}
	decryptedShare := &share.Share{
		Secret:  "secret",
		Entropy: share.EntropyProject,
		UserID:  userID,
	}

	reference := "sig_reference"

	projectWithoutRequiredOTP := &project.Project{
		ID:        "project_id",
		Name:      "test",
		APIKey:    "API_K",
		APISecret: "API_K",
		Enable2FA: false,
	}

	projectWithRequiredOTP := &project.Project{
		ID:        "project_id",
		Name:      "test",
		APIKey:    "API_K",
		APISecret: "API_K",
		Enable2FA: true,
	}

	tc := []struct {
		name    string
		opts    []Option
		wantErr error
		want    *share.Share
		project *project.Project
		mock    func()
	}{
		{
			name:    "success",
			wantErr: nil,
			want:    plainShare,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(plainShare, nil)
			},
		},
		{
			name:    "encrypted success",
			wantErr: nil,
			want:    decryptedShare,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "raw part rejected with OTP required",
			wantErr: domainErrors.ErrOTPVerificationRequired,
			want:    nil,
			project: projectWithRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "encrypted success with session",
			wantErr: nil,
			want:    decryptedShare,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				encryptionPartsRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				encryptionPartsRepo.On("Get", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(string(storedProjectPartBytesWithoutOTP), nil)
				encryptionPartsRepo.On("Delete", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)

			},
			opts: []Option{
				WithEncryptionSession("sessionID"),
			},
		},
		{
			name:    "encrypted success with session OTP required",
			wantErr: nil,
			want:    decryptedShare,
			project: projectWithRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				encryptionPartsRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				encryptionPartsRepo.On("Get", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(string(storedProjectPartBytesWithOTP), nil)
				encryptionPartsRepo.On("Set", mock.Anything, "recovery-change:sessionID", mock.Anything).Return(nil)
				encryptionPartsRepo.On("Delete", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)

			},
			opts: []Option{
				WithEncryptionSession("sessionID"),
			},
		},
		{
			name:    "encrypted failed with session OTP required",
			wantErr: domainErrors.ErrOTPVerificationRequired,
			want:    nil,
			project: projectWithRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				encryptionPartsRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				encryptionPartsRepo.On("Get", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(string(storedProjectPartBytesWithoutOTP), nil)
				encryptionPartsRepo.On("Delete", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)

			},
			opts: []Option{
				WithEncryptionSession("sessionID"),
			},
		},
		{
			name:    "encryption part required",
			wantErr: domainErrors.ErrEncryptionPartRequired,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
			},
		},
		{
			name:    "encryption not configured",
			wantErr: domainErrors.ErrEncryptionPartNotFound,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(nil, domainErrors.ErrEncryptionPartNotFound)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)

			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "invalid encryption part",
			wantErr: domainErrors.ErrInvalidEncryptionPart,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart("invalid-key"),
			},
		},
		{
			name:    "well-formed encryption part from another key",
			wantErr: domainErrors.ErrInvalidEncryptionPart,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(otherProjectPart)),
			},
		},
		{
			name:    "decryption error",
			wantErr: domainErrors.ErrInternal,
			project: projectWithoutRequiredOTP,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(decryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "share not found",
			wantErr: domainErrors.ErrShareNotFound,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(nil, domainErrors.ErrShareNotFound)
				shareRepo.On("GetByReferenceAndKeychain", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
			},
		},
		{
			name:    "get share repository error",
			wantErr: domainErrors.ErrInternal,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(nil, errors.New("repository error"))
			},
		},
		{
			name:    "get encryption part repository error",
			wantErr: domainErrors.ErrInternal,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(nil, errors.New("repository error"))
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "encryption part not found",
			wantErr: domainErrors.ErrEncryptionPartNotFound,
			project: projectWithoutRequiredOTP,
			mock: func() {
				tmpEncryptedShare := *encryptedShare
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&tmpEncryptedShare, nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(nil, domainErrors.ErrEncryptionPartNotFound)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			tt.mock()
			if tt.project != nil {
				projectRepo.On("Get", mock.Anything, "project_id").Return(tt.project, nil)
			}
			ass := assert.New(t)
			s, err := app.GetShareByReference(ctx, reference, tt.opts...)
			ass.Equal(tt.wantErr, domainErrors.Public(err))
			ass.Equal(tt.want, s)
		})
	}
}

func TestShareApplication_GetShareEncryption(t *testing.T) {
	ctx := contexter.WithProjectID(context.Background(), "project_id")
	ctx = contexter.WithUserID(ctx, "user_id")

	userRepo := new(usermockedrepo.MockUserRepository)
	shareRepo := new(sharemockrepo.MockShareRepository)
	projectRepo := new(projectmockrepo.MockProjectRepository)
	encryptionPartsRepo := new(encryptionpartsmockrepo.MockEncryptionPartsRepository)
	encryptionFactory := encryption.NewEncryptionFactory(encryptionPartsRepo, projectRepo)
	keychainRepo := new(keychainmockrepo.MockKeychainRepository)
	shareSvc := sharesvc.New(shareRepo, keychainRepo)
	app := New(shareSvc, shareRepo, projectRepo, userRepo, encryptionFactory)

	key, err := random.GenerateRandomString(32)
	if err != nil {
		t.Fatalf("%s", key)
	}

	// Create a project-based share (no encryption details)
	projectShare := &share.Share{
		Secret:  "project-secret",
		Entropy: share.EntropyProject,
	}
	// Create a user-based share (encryption details must include pbkdf2 config details)

	encryptionInfo := share.EncryptionParameters{
		Digest:     "sha256",
		Length:     256,
		Salt:       "ipebre",
		Iterations: 1337,
	}
	userShare := &share.Share{
		Secret:               "user-secret",
		Entropy:              share.EntropyUser,
		EncryptionParameters: &encryptionInfo,
	}

	// Create a none-entropy share
	noneShare := &share.Share{
		Secret:  "none-secret",
		Entropy: share.EntropyNone,
	}

	tc := []struct {
		name        string
		wantErr     error
		wantEntropy share.Entropy
		wantDetails *share.EncryptionParameters
		mock        func()
	}{
		{
			name:        "Get project-based share",
			wantErr:     nil,
			wantEntropy: share.EntropyProject,
			wantDetails: nil,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(projectShare, nil)
			},
		},
		{
			name:        "Get user-based share",
			wantErr:     nil,
			wantEntropy: share.EntropyUser,
			wantDetails: &encryptionInfo,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(userShare, nil)
			},
		},
		{
			name:        "Get none-entropy share",
			wantErr:     nil,
			wantEntropy: share.EntropyNone,
			wantDetails: nil,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(noneShare, nil)
			},
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			tt.mock()
			ass := assert.New(t)
			ent, det, err := app.GetShareEncryption(ctx)
			ass.Equal(tt.wantErr, domainErrors.Public(err))
			ass.Equal(tt.wantEntropy, ent)
			ass.Equal(tt.wantDetails, det)
		})
	}
}

func TestShareApplication_RegisterShare(t *testing.T) {
	ctx := contexter.WithProjectID(context.Background(), "project_id")
	ctx = contexter.WithUserID(ctx, "user_id")
	ctx = contexter.WithExternalUserID(ctx, "ext_user")
	ctx = contexter.WithProviderID(ctx, "provider_id")
	userRepo := new(usermockedrepo.MockUserRepository)
	shareRepo := new(sharemockrepo.MockShareRepository)
	projectRepo := new(projectmockrepo.MockProjectRepository)
	encryptionPartsRepo := new(encryptionpartsmockrepo.MockEncryptionPartsRepository)
	encryptionFactory := encryption.NewEncryptionFactory(encryptionPartsRepo, projectRepo)
	keychainRepo := new(keychainmockrepo.MockKeychainRepository)
	shareSvc := sharesvc.New(shareRepo, keychainRepo)
	app := New(shareSvc, shareRepo, projectRepo, userRepo, encryptionFactory)
	key, err := random.GenerateRandomString(32)
	if err != nil {
		t.Fatalf("%s", key)
	}

	storedPart, projectPart, err := project.SplitKey(key)
	if err != nil {
		t.Fatalf("failed to generate encryption key: %v", err)
	}

	encryptedSecret, err := cypher.Encrypt("secret", key)
	if err != nil {
		t.Fatalf("failed to cypher secret: %v", err)
	}

	plainShare := &share.Share{
		Secret:  "secret",
		UserID:  "user_id",
		Entropy: share.EntropyNone,
	}
	encryptedShare := &share.Share{
		Secret:  encryptedSecret,
		UserID:  "user_id",
		Entropy: share.EntropyProject,
	}

	testKeychainID := uuid.NewString()
	testKeychain := &keychain.Keychain{
		ID:     testKeychainID,
		UserID: "user_id",
	}

	projectWithout2FA := &project.Project{ID: "project_id", Enable2FA: false}
	projectWith2FA := &project.Project{ID: "project_id", Enable2FA: true}
	sessionFor := func(userID string, otpVerified, signupOnly bool) string {
		b, err := json.Marshal(share.EncryptionPart{
			ProviderID:  "provider_id",
			EncPart:     string(projectPart),
			ProjectID:   "project_id",
			UserID:      userID,
			OTPVerified: otpVerified,
			SignupOnly:  signupOnly,
		})
		if err != nil {
			t.Fatalf("failed to marshal project part: %v", err)
		}
		return string(b)
	}
	// Mocks for a register that gets as far as storing the share.
	mockCreate := func(withSession string) {
		shareRepo.ExpectedCalls = nil
		projectRepo.ExpectedCalls = nil
		keychainRepo.ExpectedCalls = nil
		encryptionPartsRepo.ExpectedCalls = nil
		shareRepo.On("GetByReferenceAndKeychain", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
		keychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)
		keychainRepo.On("Get", mock.Anything, mock.Anything).Return(testKeychain, nil)
		shareRepo.On("GetByUserID", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
		shareRepo.On("Create", mock.Anything, mock.Anything).Return(nil)
		projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
		projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
		if withSession != "" {
			encryptionPartsRepo.On("Get", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(withSession, nil)
			encryptionPartsRepo.On("Delete", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(nil)
			encryptionPartsRepo.On("Set", mock.Anything, "recovery-change:sessionID", mock.Anything).Return(nil)
		}
	}

	tc := []struct {
		name    string
		opts    []Option
		share   *share.Share
		project *project.Project
		wantErr error
		mock    func()
	}{
		{
			name:    "2FA: raw part rejected",
			wantErr: domainErrors.ErrOTPVerificationRequired,
			share:   &share.Share{Secret: "secret", Entropy: share.EntropyProject},
			project: projectWith2FA,
			mock:    func() { mockCreate("") },
			opts:    []Option{WithEncryptionPart(string(projectPart))},
		},
		{
			name:    "2FA: session without OTP rejected",
			wantErr: domainErrors.ErrOTPVerificationRequired,
			share:   &share.Share{Secret: "secret", Entropy: share.EntropyProject},
			project: projectWith2FA,
			mock:    func() { mockCreate(sessionFor("ext_user", false, false)) },
			opts:    []Option{WithEncryptionSession("sessionID")},
		},
		{
			name:    "2FA: another user's OTP session rejected",
			wantErr: domainErrors.ErrInvalidEncryptionSession,
			share:   &share.Share{Secret: "secret", Entropy: share.EntropyProject},
			project: projectWith2FA,
			mock:    func() { mockCreate(sessionFor("someone_else", true, false)) },
			opts:    []Option{WithEncryptionSession("sessionID")},
		},
		{
			name:    "2FA: own OTP session accepted",
			wantErr: nil,
			share:   &share.Share{Secret: "secret", Entropy: share.EntropyProject},
			project: projectWith2FA,
			mock:    func() { mockCreate(sessionFor("ext_user", true, false)) },
			opts:    []Option{WithEncryptionSession("sessionID")},
		},
		{
			name:    "2FA: own signup session accepted",
			share:   &share.Share{Secret: "secret", Entropy: share.EntropyProject},
			project: projectWith2FA,
			mock:    func() { mockCreate(sessionFor("ext_user", false, true)) },
			opts:    []Option{WithEncryptionSession("sessionID")},
		},
		{
			name:    "2FA: another user's signup session rejected",
			wantErr: domainErrors.ErrInvalidEncryptionSession,
			share:   &share.Share{Secret: "secret", Entropy: share.EntropyProject},
			project: projectWith2FA,
			mock:    func() { mockCreate(sessionFor("someone_else", false, true)) },
			opts:    []Option{WithEncryptionSession("sessionID")},
		},
		{
			name:    "2FA: preregistration with raw part accepted",
			wantErr: nil,
			share:   &share.Share{Secret: "secret", Entropy: share.EntropyProject},
			project: projectWith2FA,
			mock:    func() { mockCreate("") },
			opts:    []Option{WithEncryptionPart(string(projectPart)), AsPreregistration()},
		},
		{
			name:    "no 2FA: session without OTP accepted",
			wantErr: nil,
			share:   &share.Share{Secret: "secret", Entropy: share.EntropyProject},
			project: projectWithout2FA,
			mock:    func() { mockCreate(sessionFor("ext_user", false, false)) },
			opts:    []Option{WithEncryptionSession("sessionID")},
		},
		{
			name:    "success",
			wantErr: nil,
			share:   plainShare,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				keychainRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceAndKeychain", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
				keychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)
				keychainRepo.On("Get", mock.Anything, mock.Anything).Return(testKeychain, nil)
				shareRepo.On("GetByUserID", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
				shareRepo.On("Create", mock.Anything, plainShare).Return(nil)
			},
		},
		{
			name:    "encrypted success",
			wantErr: nil,
			share:   encryptedShare,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				keychainRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceAndKeychain", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
				keychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)
				keychainRepo.On("Get", mock.Anything, mock.Anything).Return(testKeychain, nil)
				shareRepo.On("GetByUserID", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
				shareRepo.On("Create", mock.Anything, encryptedShare).Return(nil)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "encryption part required",
			wantErr: domainErrors.ErrEncryptionPartRequired,
			share:   encryptedShare,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
			},
		},
		{
			name:    "encryption not configured",
			wantErr: domainErrors.ErrEncryptionPartNotFound,
			share:   encryptedShare,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(nil, domainErrors.ErrEncryptionPartNotFound)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart(string(projectPart)),
			},
		},
		{
			name:    "invalid encryption part",
			wantErr: domainErrors.ErrInvalidEncryptionPart,
			share:   encryptedShare,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
				projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
				projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			},
			opts: []Option{
				WithEncryptionPart("invalid-key"),
			},
		},
		{
			name:    "share already exists",
			wantErr: domainErrors.ErrShareAlreadyExists,
			share:   plainShare,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				keychainRepo.ExpectedCalls = nil
				shareRepo.On("Create", mock.Anything, mock.Anything).Return(domainErrors.ErrShareAlreadyExists)
				keychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)
				keychainRepo.On("Get", mock.Anything, mock.Anything).Return(testKeychain, nil)
				shareRepo.On("GetByUserID", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
			},
		},
		{
			name:    "repository error",
			wantErr: domainErrors.ErrInternal,
			share:   plainShare,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, mock.Anything, mock.Anything).Return(nil, errors.New("repository error"))
			},
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			tt.mock()
			p := tt.project
			if p == nil {
				p = projectWithout2FA
			}
			projectRepo.On("Get", mock.Anything, "project_id").Return(p, nil)
			ass := assert.New(t)
			err := app.RegisterShare(ctx, tt.share, tt.opts...)
			ass.Equal(tt.wantErr, domainErrors.Public(err))
		})
	}
}

func TestShareApplication_DeleteShare(t *testing.T) {
	ctx := contexter.WithProjectID(context.Background(), "project_id")
	ctx = contexter.WithUserID(ctx, "user_id")
	userRepo := new(usermockedrepo.MockUserRepository)
	shareRepo := new(sharemockrepo.MockShareRepository)
	projectRepo := new(projectmockrepo.MockProjectRepository)
	encryptionPartsRepo := new(encryptionpartsmockrepo.MockEncryptionPartsRepository)
	encryptionFactory := encryption.NewEncryptionFactory(encryptionPartsRepo, projectRepo)
	keychainRepo := new(keychainmockrepo.MockKeychainRepository)
	shareSvc := sharesvc.New(shareRepo, keychainRepo)
	app := New(shareSvc, shareRepo, projectRepo, userRepo, encryptionFactory)

	testKeychain := &keychain.Keychain{
		ID:     "test_keychain",
		UserID: "user_id",
	}

	reference := "some-reference"

	tc := []struct {
		name      string
		wantErr   error
		mock      func()
		reference *string
	}{
		{
			name:    "success",
			wantErr: nil,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&share.Share{ID: "share-id"}, nil)
				shareRepo.On("Delete", mock.Anything, mock.Anything).Return(nil)
			},
		},
		{
			name:    "success (by reference)",
			wantErr: nil,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&share.Share{ID: "share-id"}, nil)
				shareRepo.On("Delete", mock.Anything, mock.Anything).Return(nil)
			},
			reference: &reference,
		},
		{
			name:    "share not found",
			wantErr: domainErrors.ErrShareNotFound,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				keychainRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceAndKeychain", mock.Anything, mock.Anything, mock.Anything).Return(nil, domainErrors.ErrShareNotFound)
				keychainRepo.On("GetByUserID", mock.Anything, mock.Anything).Return(testKeychain, nil)
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, share.DefaultReference, "project_id", "user_id").Return(nil, domainErrors.ErrShareNotFound)
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(nil, domainErrors.ErrShareNotFound)
			},
		},
		{
			name:    "share not found (by reference)",
			wantErr: domainErrors.ErrShareNotFound,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				keychainRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(nil, domainErrors.ErrShareNotFound)
			},
			reference: &reference,
		},
		{
			name:    "repository error",
			wantErr: domainErrors.ErrInternal,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(nil, errors.New("repository error"))
			},
		},
		{
			name:    "delete error",
			wantErr: domainErrors.ErrInternal,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByUserID", mock.Anything, "user_id").Return(&share.Share{ID: "share-id"}, nil)
				shareRepo.On("Delete", mock.Anything, mock.Anything).Return(errors.New("repository error"))
			},
		},
		{
			name:    "project-encrypted share without 2FA",
			wantErr: nil,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&share.Share{ID: "share-id", Entropy: share.EntropyProject}, nil)
				projectRepo.On("Get", mock.Anything, "project_id").Return(&project.Project{ID: "project_id", Enable2FA: false}, nil)
				shareRepo.On("Delete", mock.Anything, "share-id").Return(nil)
			},
			reference: &reference,
		},
		{
			name:    "project-encrypted share on 2FA project without session",
			wantErr: domainErrors.ErrOTPVerificationRequired,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				projectRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, "project_id", "user_id").Return(&share.Share{ID: "share-id", Entropy: share.EntropyProject}, nil)
				projectRepo.On("Get", mock.Anything, "project_id").Return(&project.Project{ID: "project_id", Enable2FA: true}, nil)
			},
			reference: &reference,
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			tt.mock()
			err := app.DeleteShare(ctx, tt.reference)
			assert.Equal(t, tt.wantErr, domainErrors.Public(err))
		})
	}
}

func TestShareApplication_UpdateShare(t *testing.T) {
	ctx := contexter.WithProjectID(context.Background(), "project_id")
	ctx = contexter.WithUserID(ctx, "user_id")
	userRepo := new(usermockedrepo.MockUserRepository)
	shareRepo := new(sharemockrepo.MockShareRepository)
	projectRepo := new(projectmockrepo.MockProjectRepository)
	encryptionPartsRepo := new(encryptionpartsmockrepo.MockEncryptionPartsRepository)
	encryptionFactory := encryption.NewEncryptionFactory(encryptionPartsRepo, projectRepo)
	keychainRepo := new(keychainmockrepo.MockKeychainRepository)
	shareSvc := sharesvc.New(shareRepo, keychainRepo)
	app := New(shareSvc, shareRepo, projectRepo, userRepo, encryptionFactory)
	updates := &share.Share{
		ID:                   "share-id",
		Secret:               "secret",
		UserID:               "user_id",
		EncryptionParameters: nil,
	}

	tc := []struct {
		name    string
		wantErr error
		mock    func()
		updates *share.Share
	}{
		{
			name:    "success",
			wantErr: nil,
			updates: updates,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, share.DefaultReference, "project_id", "user_id").Return(&share.Share{ID: "share-id"}, nil)
				shareRepo.On("Update", mock.Anything, mock.Anything).Return(nil)
			},
		},
		{
			name:    "share not found",
			wantErr: domainErrors.ErrShareNotFound,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				keychainRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, share.DefaultReference, "project_id", "user_id").Return(nil, domainErrors.ErrShareNotFound)
			},
		},
		{
			name:    "repository error",
			wantErr: domainErrors.ErrInternal,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, share.DefaultReference, "project_id", "user_id").Return(nil, errors.New("repository error"))
			},
		},
		{
			name:    "delete error",
			updates: updates,
			wantErr: domainErrors.ErrInternal,
			mock: func() {
				shareRepo.ExpectedCalls = nil
				shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, share.DefaultReference, "project_id", "user_id").Return(&share.Share{ID: "share-id"}, nil)
				shareRepo.On("Update", mock.Anything, mock.Anything).Return(errors.New("repository error"))
			},
		},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			tt.mock()
			ass := assert.New(t)
			_, err := app.UpdateShare(ctx, tt.updates, "default")
			ass.Equal(tt.wantErr, domainErrors.Public(err))
		})
	}
}

// The bulk recovery-info lookups are scoped by the project the caller
// authenticated as; the repository is where that scope is applied.
func TestShareApplication_BulkEncryptionLookupsUseAuthenticatedProject(t *testing.T) {
	ctx := contexter.WithProjectID(context.Background(), "project_id")
	shareRepo := new(sharemockrepo.MockShareRepository)
	shareRepo.Test(t)
	app := New(nil, shareRepo, nil, nil, nil)

	references := []string{"ref-1", "ref-2"}
	externalUserIDs := []string{"ext-1", "ext-2"}
	reference := "ref-1"
	byReference := map[string]share.RecoveryInfo{"ref-1": {Entropy: share.EntropyNone}}
	byUser := map[string]share.RecoveryInfo{"ext-1": {Entropy: share.EntropyProject}}
	shareRepo.On("GetSharesEncryptionForProjectAndReferences", mock.Anything, "project_id", references).Return(byReference, nil)
	shareRepo.On("GetSharesEncryptionForProjectAndExternalUserIDs", mock.Anything, "project_id", externalUserIDs, &reference).Return(byUser, nil)

	got, err := app.GetSharesEncryptionForReferences(ctx, references)
	assert.NoError(t, err)
	assert.Equal(t, byReference, got)

	got, err = app.GetSharesEncryptionForUsers(ctx, externalUserIDs, &reference)
	assert.NoError(t, err)
	assert.Equal(t, byUser, got)
}

// On 2FA projects, UpdateShare takes the caller's OTP-verified session, as
// the reads do.
func TestShareApplication_UpdateShare_2FA(t *testing.T) {
	ctx := contexter.WithProjectID(context.Background(), "project_id")
	ctx = contexter.WithUserID(ctx, "user_id")
	ctx = contexter.WithExternalUserID(ctx, "ext_user")
	ctx = contexter.WithProviderID(ctx, "provider_id")
	userRepo := new(usermockedrepo.MockUserRepository)
	shareRepo := new(sharemockrepo.MockShareRepository)
	projectRepo := new(projectmockrepo.MockProjectRepository)
	encryptionPartsRepo := new(encryptionpartsmockrepo.MockEncryptionPartsRepository)
	encryptionFactory := encryption.NewEncryptionFactory(encryptionPartsRepo, projectRepo)
	keychainRepo := new(keychainmockrepo.MockKeychainRepository)
	shareSvc := sharesvc.New(shareRepo, keychainRepo)
	app := New(shareSvc, shareRepo, projectRepo, userRepo, encryptionFactory)
	key, err := random.GenerateRandomString(32)
	if err != nil {
		t.Fatalf("%s", key)
	}
	storedPart, projectPart, err := project.SplitKey(key)
	if err != nil {
		t.Fatalf("failed to generate encryption key: %v", err)
	}
	sessionFor := func(userID string, otpVerified bool) string {
		b, err := json.Marshal(share.EncryptionPart{
			ProviderID:  "provider_id",
			EncPart:     string(projectPart),
			ProjectID:   "project_id",
			UserID:      userID,
			OTPVerified: otpVerified,
		})
		if err != nil {
			t.Fatalf("failed to marshal project part: %v", err)
		}
		return string(b)
	}

	tc := []struct {
		name    string
		enable  bool
		session string
		opts    []Option
		wantErr error
	}{
		{name: "raw part rejected", enable: true, opts: []Option{WithEncryptionPart(string(projectPart))}, wantErr: domainErrors.ErrOTPVerificationRequired},
		{name: "session without OTP rejected", enable: true, session: sessionFor("ext_user", false), opts: []Option{WithEncryptionSession("sessionID")}, wantErr: domainErrors.ErrOTPVerificationRequired},
		{name: "another user's OTP session rejected", enable: true, session: sessionFor("someone_else", true), opts: []Option{WithEncryptionSession("sessionID")}, wantErr: domainErrors.ErrInvalidEncryptionSession},
		{name: "own OTP session accepted", enable: true, session: sessionFor("ext_user", true), opts: []Option{WithEncryptionSession("sessionID")}},
		{name: "no 2FA: raw part accepted", enable: false, opts: []Option{WithEncryptionPart(string(projectPart))}},
	}

	for _, tt := range tc {
		t.Run(tt.name, func(t *testing.T) {
			shareRepo.ExpectedCalls = nil
			projectRepo.ExpectedCalls = nil
			encryptionPartsRepo.ExpectedCalls = nil
			shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, share.DefaultReference, "project_id", "user_id").Return(&share.Share{ID: "share-id", Secret: "old", Entropy: share.EntropyProject}, nil)
			shareRepo.On("Update", mock.Anything, mock.Anything).Return(nil)
			projectRepo.On("Get", mock.Anything, "project_id").Return(&project.Project{ID: "project_id", Enable2FA: tt.enable}, nil)
			projectRepo.On("GetEncryptionKey", mock.Anything, "project_id").Return(&project.EncryptionKey{Part: project.StoredPart(storedPart)}, nil)
			projectRepo.On("HasSuccessfulMigration", mock.Anything, "project_id").Return(true, nil)
			if tt.session != "" {
				encryptionPartsRepo.On("Get", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(tt.session, nil)
				encryptionPartsRepo.On("Delete", mock.Anything, share.EncryptionSessionKey("sessionID")).Return(nil)
			}

			_, err := app.UpdateShare(ctx, &share.Share{Secret: "updated", Entropy: share.EntropyProject}, "default", tt.opts...)
			assert.ErrorIs(t, err, tt.wantErr)
			if tt.wantErr != nil {
				shareRepo.AssertNotCalled(t, "Update", mock.Anything, mock.Anything)
			}
		})
	}
}
