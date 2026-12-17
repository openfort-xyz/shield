package shareapp

import (
	"context"
	"testing"

	"github.com/openfort-xyz/shield/internal/adapters/encryption"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/mocks/keychainmockrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/mocks/projectmockrepo"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/mocks/sharemockrepo"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/keychain"
	"github.com/openfort-xyz/shield/internal/core/domain/project"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
	"github.com/openfort-xyz/shield/internal/core/services/sharesvc"
	"github.com/openfort-xyz/shield/pkg/contexter"
	"github.com/openfort-xyz/shield/pkg/cypher"
	"github.com/openfort-xyz/shield/pkg/random"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// Errors are logged once, at the edge, so each must itself name what the
// caller asked for: that is all an operator reading the log line gets.
func TestErrorsNameTheirShare(t *testing.T) {
	const userID, projectID, reference, keychainID = "user_id", "project_id", "test-reference", "keychain_id"
	ctx := contexter.WithUserID(contexter.WithProjectID(context.Background(), projectID), userID)
	ref := reference

	shareRepo := new(sharemockrepo.MockShareRepository)
	keychainRepo := new(keychainmockrepo.MockKeychainRepository)
	projectRepo := new(projectmockrepo.MockProjectRepository)
	app := New(sharesvc.New(shareRepo, keychainRepo), shareRepo, projectRepo, nil, encryption.NewEncryptionFactory(nil, projectRepo))
	keychainRepo.On("GetByUserID", mock.Anything, userID).Return(&keychain.Keychain{ID: keychainID, UserID: userID}, nil)
	shareRepo.On("GetByUserID", mock.Anything, userID).Return(nil, domainErrors.ErrShareNotFound)
	byReference := shareRepo.On("GetByReferenceForProjectAndUserID", mock.Anything, reference, projectID, userID)

	shareRepo.On("GetByReferenceAndKeychain", mock.Anything, reference, keychainID).Return(nil, domainErrors.ErrShareNotFound)
	_, err := app.GetKeychainShares(ctx, &ref)
	require.ErrorIs(t, err, domainErrors.ErrShareNotFound)
	require.ErrorContains(t, err, reference)
	require.ErrorContains(t, err, keychainID)

	byReference.Return(nil, domainErrors.ErrShareNotFound)
	_, err = app.GetShareByReference(ctx, reference)
	require.ErrorIs(t, err, domainErrors.ErrShareNotFound)
	require.ErrorContains(t, err, reference)

	// A share encrypted under another key than the caller's part rebuilds.
	key, err := random.GenerateRandomString(32)
	require.NoError(t, err)
	storedPart, _, err := project.SplitKey(key)
	require.NoError(t, err)
	_, otherPart, err := project.SplitKey(key)
	require.NoError(t, err)
	secret, err := cypher.Encrypt("secret", key)
	require.NoError(t, err)
	byReference.Return(&share.Share{ID: "share-id", Reference: &ref, Secret: secret, Entropy: share.EntropyProject}, nil)
	projectRepo.On("GetEncryptionKey", mock.Anything, projectID).Return(&project.EncryptionKey{Part: storedPart}, nil)
	projectRepo.On("HasSuccessfulMigration", mock.Anything, projectID).Return(true, nil)
	projectRepo.On("Get", mock.Anything, projectID).Return(&project.Project{ID: projectID}, nil)

	_, err = app.GetShareByReference(ctx, reference, WithEncryptionPart(string(otherPart)))
	require.ErrorIs(t, err, domainErrors.ErrInvalidEncryptionPart)
	require.ErrorContains(t, err, "share-id")
	require.ErrorContains(t, err, "encryption part")
}
