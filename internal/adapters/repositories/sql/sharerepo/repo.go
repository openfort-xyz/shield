package sharerepo

import (
	"context"
	"log/slog"

	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"

	"github.com/google/uuid"
	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
	"github.com/openfort-xyz/shield/internal/core/ports/repositories"
	"github.com/openfort-xyz/shield/pkg/cypher"
	"github.com/openfort-xyz/shield/pkg/logger"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type repository struct {
	db     *sql.Client
	logger *slog.Logger
}

const normalizedReference = "COALESCE(NULLIF(shld_shares.reference, ''), '" + share.DefaultReference + "')"
const oldestShareFirst = "shld_shares.created_at ASC NULLS LAST, shld_shares.id ASC"

func shareReference(reference *string) string {
	if reference == nil || *reference == "" {
		return share.DefaultReference
	}
	return *reference
}

func New(db *sql.Client) repositories.ShareRepository {
	return &repository{db: db, logger: logger.New("share_repository")}
}

func (s *Share) toDomain() *share.Share {
	shr := &share.Share{
		ID:         s.ID,
		Secret:     s.Data,
		Entropy:    s.Entropy,
		KeychainID: s.KeyChainID,
		Reference:  s.Reference,
		EncryptionParameters: share.EncryptionParameters{
			Salt: s.Salt, Iterations: s.Iterations, Length: s.Length, Digest: s.Digest,
		}.OrNil(),
		ShareStorageMethodID: s.ShareStorageMethodID,
	}
	if s.UserID != nil {
		shr.UserID = *s.UserID
	}
	if s.Entropy == share.EntropyPasskey && s.PasskeyReference != nil {
		shr.PasskeyReference = &share.PasskeyReference{
			PasskeyID:  s.PasskeyReference.PasskeyID,
			PasskeyEnv: share.ParsePasskeyEnv(s.PasskeyReference.PasskeyEnv),
		}
	}
	return shr
}

func toDatabase(s *share.Share) *Share {
	shr := &Share{
		ID:                   s.ID,
		Data:                 s.Secret,
		KeyChainID:           s.KeychainID,
		Reference:            s.Reference,
		ShareStorageMethodID: s.ShareStorageMethodID,
		Entropy:              s.Entropy,
	}
	if s.UserID != "" {
		shr.UserID = &s.UserID
	}
	if p := s.EncryptionParameters; p != nil {
		shr.Salt, shr.Iterations, shr.Length, shr.Digest = p.Salt, p.Iterations, p.Length, p.Digest
	}
	if s.Entropy == share.EntropyPasskey && s.PasskeyReference != nil {
		shr.PasskeyReference = &PasskeyReference{
			PasskeyID:      s.PasskeyReference.PasskeyID,
			PasskeyEnv:     s.PasskeyReference.PasskeyEnv.Format(),
			ShareReference: s.ID,
		}
	}
	return shr
}

func (r *repository) Create(ctx context.Context, shr *share.Share) error {
	if shr.ID == "" {
		shr.ID = uuid.NewString()
	}
	dbShr := toDatabase(shr)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := checkGuard(tx, shr.EncryptionGuard); err != nil {
			return err
		}
		if dbShr.UserID != nil {
			ref := shareReference(dbShr.Reference)
			// Serialize the existence check and insert for this owner and reference.
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext(?), hashtext(?))", "shield-share:"+*dbShr.UserID, ref).Error; err != nil {
				return err
			}
			var exists bool
			if err := tx.Raw(`SELECT EXISTS (
				SELECT 1 FROM shld_shares WHERE user_id = ? AND deleted_at IS NULL AND `+normalizedReference+` = ?
			)`, *dbShr.UserID, ref).Scan(&exists).Error; err != nil {
				return err
			}
			if exists {
				return domainErrors.ErrShareAlreadyExists
			}
		}
		return tx.Create(dbShr).Error
	})
}

// oldest returns the first share of query, which holds the owner's filters.
func oldest(query *gorm.DB) (*share.Share, error) {
	dbShr := &Share{}
	if err := query.Joins("PasskeyReference").Order(oldestShareFirst).First(dbShr).Error; err != nil {
		return nil, sql.OrNotFound(err, domainErrors.ErrShareNotFound)
	}
	return dbShr.toDomain(), nil
}

func (r *repository) sharesForKeychain(ctx context.Context, keychainID string) *gorm.DB {
	return r.db.WithContext(ctx).
		Joins("JOIN shld_keychains ON shld_keychains.id = shld_shares.keychain_id AND shld_keychains.user_id = shld_shares.user_id").
		Where("shld_shares.keychain_id = ? AND shld_keychains.deleted_at IS NULL", keychainID)
}

// ListByKeychainID returns the oldest share of each reference in the keychain.
func (r *repository) ListByKeychainID(ctx context.Context, keychainID string) ([]*share.Share, error) {
	var dbShares []*Share
	err := r.sharesForKeychain(ctx, keychainID).Joins("PasskeyReference").Order(oldestShareFirst).Find(&dbShares).Error
	if err != nil {
		return nil, err
	}

	var shares []*share.Share
	seen := make(map[string]bool, len(dbShares))
	for _, dbShr := range dbShares {
		if ref := shareReference(dbShr.Reference); !seen[ref] {
			seen[ref] = true
			shares = append(shares, dbShr.toDomain())
		}
	}
	return shares, nil
}

func (r *repository) GetByReferenceAndKeychain(ctx context.Context, reference, keychainID string) (*share.Share, error) {
	return oldest(r.sharesForKeychain(ctx, keychainID).Where(normalizedReference+" = ?", shareReference(&reference)))
}

func (r *repository) GetByReferenceAndProjectID(ctx context.Context, reference, projectID string) (*share.Share, error) {
	// A project-wide reference is ambiguous when different users own it.
	var owners []string
	err := r.db.WithContext(ctx).Model(&Share{}).
		Joins("JOIN shld_users ON shld_shares.user_id = shld_users.id").
		Where(normalizedReference+" = ? AND shld_users.project_id = ?", shareReference(&reference), projectID).
		Distinct("shld_shares.user_id").Limit(2).Pluck("shld_shares.user_id", &owners).Error
	if err != nil {
		return nil, err
	}
	switch len(owners) {
	case 0:
		return nil, domainErrors.ErrShareNotFound
	case 1:
		return r.GetByReferenceForProjectAndUserID(ctx, reference, projectID, owners[0])
	default:
		return nil, domainErrors.ErrAmbiguousShareReference
	}
}

func (r *repository) GetByReferenceForProjectAndUserID(ctx context.Context, reference, projectID, userID string) (*share.Share, error) {
	return oldest(r.db.WithContext(ctx).
		Joins("JOIN shld_users ON shld_shares.user_id = shld_users.id").
		Where(normalizedReference+" = ? AND shld_users.project_id = ? AND shld_shares.user_id = ?", shareReference(&reference), projectID, userID))
}

func (r *repository) GetByUserID(ctx context.Context, userID string) (*share.Share, error) {
	return oldest(r.db.WithContext(ctx).Where("shld_shares.user_id = ? AND shld_shares.keychain_id IS NULL", userID))
}

func (r *repository) Delete(ctx context.Context, shareID string) error {
	return r.db.WithContext(ctx).Where("id = ?", shareID).Delete(&Share{}).Error
}

func (r *repository) ListProjectIDAndEntropy(ctx context.Context, projectID string, entropy share.Entropy) ([]*share.Share, error) {
	var dbShares []*Share
	err := r.db.WithContext(ctx).Joins("PasskeyReference").
		Joins("JOIN shld_users ON shld_shares.user_id = shld_users.id").
		Where("shld_users.project_id = ? AND shld_shares.entropy = ?", projectID, entropy).
		Find(&dbShares).Error
	if err != nil {
		return nil, err
	}
	shares := make([]*share.Share, len(dbShares))
	for i, dbShr := range dbShares {
		shares[i] = dbShr.toDomain()
	}
	return shares, nil
}

func (r *repository) UpdateProjectEncryption(ctx context.Context, shareID, plain, encrypted string, guard *share.EncryptionGuard) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := checkGuard(tx, guard); err != nil {
			return err
		}
		res := tx.Model(&Share{}).Where("id = ? AND entropy = ? AND data = ?", shareID, share.EntropyNone, plain).
			Updates(map[string]any{"data": encrypted, "entropy": share.EntropyProject})
		if res.Error == nil && res.RowsAffected == 0 {
			r.logger.WarnContext(ctx, "share changed since it was read; left as is", slog.String("id", shareID))
		}
		return res.Error
	})
}

// Update writes the share's non-empty fields.
func (r *repository) Update(ctx context.Context, shr *share.Share) error {
	dbShr := toDatabase(shr)
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := checkGuard(tx, shr.EncryptionGuard); err != nil {
			return err
		}
		if state := shr.ExpectedUpdate; state != nil {
			var current Share
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Select("id").
				Where("id = ? AND entropy = ? AND data = ?", dbShr.ID, state.Entropy, state.Secret).
				Take(&current).Error
			if err != nil {
				return sql.OrNotFound(err, domainErrors.ErrShareChanged)
			}
		}
		if ref := dbShr.PasskeyReference; ref != nil {
			// WHERE clause is necessary for GORM >= v2 (it won't figure out which field to change even if PK is provided otherwise)
			err := tx.Model(&PasskeyReference{}).Where("share_reference = ?", ref.ShareReference).Save(ref).Error
			if err != nil {
				return err
			}
		}
		return tx.Session(&gorm.Session{FullSaveAssociations: true}).
			Model(&Share{}).Where("id = ?", dbShr.ID).Updates(dbShr).Error
	})
}

func (r *repository) GetShareStorageMethods(ctx context.Context) ([]*share.StorageMethod, error) {
	var methods []*share.StorageMethod
	err := r.db.WithContext(ctx).Model(&ShareStorageMethod{}).Find(&methods).Error
	return methods, err
}

func (r *repository) GetSharesEncryptionForProjectAndReferences(ctx context.Context, projectID string, references []string) (map[string]share.RecoveryInfo, error) {
	return r.recoveryInfo(ctx, references, "shld_shares.reference", r.db.Where("shld_users.project_id = ?", projectID))
}

func (r *repository) GetSharesEncryptionForProjectAndExternalUserIDs(ctx context.Context, projectID string, userIDs []string, reference *string) (map[string]share.RecoveryInfo, error) {
	filter := r.db.Where("shld_users.project_id = ?", projectID)
	if reference != nil {
		filter = filter.Where(normalizedReference+" = ?", shareReference(reference))
	}
	return r.recoveryInfo(ctx, userIDs, "shld_external_users.external_user_id", filter)
}

// recoveryInfo returns how the oldest share of each key can be recovered,
// where column holds the key. One row per key, whatever the number of shares:
// many users of a project can share a reference such as "default".
func (r *repository) recoveryInfo(ctx context.Context, keys []string, column string, filter *gorm.DB) (map[string]share.RecoveryInfo, error) {
	info := make(map[string]share.RecoveryInfo, len(keys))
	if len(keys) == 0 {
		return info, nil
	}
	query := r.db.WithContext(ctx).Table("shld_shares").
		Select("DISTINCT ON (" + column + ") " + column + " AS key, shld_shares.entropy, p.passkey_id, p.passkey_env").
		Joins("LEFT JOIN shld_passkey_references p ON shld_shares.id = p.share_reference").
		Joins("JOIN shld_users ON shld_shares.user_id = shld_users.id")
	if column != "shld_shares.reference" {
		query = query.Joins("JOIN shld_external_users ON shld_external_users.user_id = shld_users.id")
	}
	var rows []struct {
		Key string
		share.RecoveryInfo
	}
	err := query.Where(filter).Where(column+" IN ? AND shld_shares.deleted_at IS NULL", keys).
		Order(column + ", " + oldestShareFirst).Find(&rows).Error
	for _, row := range rows {
		info[row.Key] = row.RecoveryInfo
	}
	return info, err
}

// checkGuard takes FOR SHARE on the project's encryption part row and fails
// with ErrEncryptionPartChanged unless it still holds the part the caller
// encrypted under. It reads the row key reconstruction reads (the first by
// id; a project can hold duplicates). A rotation commit holds FOR UPDATE on
// the part rows and replaces the part in place, so a write that read the part
// before the commit blocks here, then sees the new part and aborts; zero rows
// also abort (TestPartRowLockSemantics). A guard for a pre-migration key also
// aborts if a successful migration row exists once the part lock is granted.
// That keeps the write out of a migration only if the migration takes FOR
// UPDATE on the part rows before it lists shares and inserts its success row
// in the same transaction. The v0.4.2 migration job does neither, so this
// does not order writes against it. A key check the row holds then must match
// the guard's key; it is compared after the part, so a write that raced a
// rotation reports the rotation. A nil guard checks nothing.
func checkGuard(tx *gorm.DB, guard *share.EncryptionGuard) error {
	if guard == nil {
		return nil
	}
	var parts []struct {
		Part     string
		KeyCheck *string
	}
	err := tx.Raw(`SELECT part, key_check FROM shld_encryption_parts WHERE project_id = ? ORDER BY id LIMIT 1 FOR SHARE`, guard.ProjectID).Scan(&parts).Error
	if err != nil {
		return err
	}
	if len(parts) == 0 || parts[0].Part != string(guard.StoredPart) {
		return domainErrors.ErrEncryptionPartChanged
	}
	if !guard.Migrated {
		migrated, err := hasMigrated(tx, guard.ProjectID)
		if err != nil {
			return err
		}
		if migrated {
			return domainErrors.ErrEncryptionPartChanged
		}
	}
	if parts[0].KeyCheck != nil && !cypher.VerifyKeyCheck(guard.Key, *parts[0].KeyCheck) {
		return domainErrors.ErrInvalidEncryptionPart
	}
	return nil
}

func hasMigrated(tx *gorm.DB, projectID string) (bool, error) {
	var migrations int64
	err := tx.Raw(`SELECT count(*) FROM shld_shamir_migrations WHERE project_id = ? AND success`, projectID).Scan(&migrations).Error
	return migrations > 0, err
}
