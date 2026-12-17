package keychainrepo

import (
	"context"
	"errors"

	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"github.com/openfort-xyz/shield/internal/core/domain/keychain"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"gorm.io/gorm"
)

type Keychain struct {
	ID        string         `gorm:"column:id;primary_key"`
	UserID    string         `gorm:"column:user_id;not null"`
	DeletedAt gorm.DeletedAt `gorm:"column:deleted_at"`
}

func (Keychain) TableName() string {
	return "shld_keychains"
}

type repository struct {
	db *sql.Client
}

func New(db *sql.Client) repositories.KeychainRepository {
	return &repository{db: db}
}

// Create checks for the user's keychain and inserts under FOR UPDATE on the
// user row: shld_keychains has no unique user_id, and FOR UPDATE also waits
// for any uncommitted keychain insert, whose foreign-key check holds FOR KEY
// SHARE on that row.
func (r *repository) Create(ctx context.Context, keychain *keychain.Keychain) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT 1 FROM shld_users WHERE id = ? FOR UPDATE`, keychain.UserID).Error; err != nil {
			return err
		}
		existing := &Keychain{}
		err := tx.Where("user_id = ?", keychain.UserID).First(existing).Error
		if err == nil {
			keychain.ID = existing.ID
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		return tx.Create(&Keychain{ID: keychain.ID, UserID: keychain.UserID}).Error
	})
}

func (r *repository) Get(ctx context.Context, keychainID string) (*keychain.Keychain, error) {
	return r.first(ctx, "id = ?", keychainID)
}

func (r *repository) GetByUserID(ctx context.Context, userID string) (*keychain.Keychain, error) {
	return r.first(ctx, "user_id = ?", userID)
}

func (r *repository) first(ctx context.Context, where, arg string) (*keychain.Keychain, error) {
	row := &Keychain{}
	if err := r.db.WithContext(ctx).Where(where, arg).First(row).Error; err != nil {
		return nil, sql.OrNotFound(err, domainErrors.ErrKeychainNotFound)
	}
	return &keychain.Keychain{ID: row.ID, UserID: row.UserID}, nil
}
