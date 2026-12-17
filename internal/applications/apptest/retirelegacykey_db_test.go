package apptest

import (
	"context"
	"database/sql"
	"errors"
	domainErrors "github.com/openfort-xyz/shield/internal/core/domain/errors"
	"testing"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/openfort-xyz/shield/internal/adapters/repositories/sql/dbtest"
	"github.com/openfort-xyz/shield/internal/applications/shareapp"
	"github.com/openfort-xyz/shield/internal/core/domain/share"
)

func retireLegacyKey(t *testing.T, apps Apps, p dbtest.Project) int64 {
	t.Helper()
	inserted, err := runRetireLegacyKey(apps, p)
	if err != nil {
		t.Fatalf("retire pre-migration key: %v", err)
	}
	return inserted
}

// runRetireLegacyKey runs the README's "Retiring pre-migration keys"
// statements, each limited to the project so that tests sharing the database
// stay apart, and returns how many migration rows the insert added.
func runRetireLegacyKey(apps Apps, p dbtest.Project) (int64, error) {
	var inserted int64
	err := apps.DB.Transaction(func(tx *gorm.DB) error {
		err := tx.Exec(`SELECT ep.id FROM shld_encryption_parts ep
			WHERE NOT EXISTS (SELECT 1 FROM shld_shamir_migrations m WHERE m.project_id = ep.project_id AND m.success)
			AND ep.project_id = ?
			FOR UPDATE OF ep`, p.ID).Error
		if err != nil {
			return err
		}
		res := tx.Exec(`INSERT INTO shld_shamir_migrations (id, project_id, success)
			SELECT gen_random_uuid()::text, ep.project_id, true
			FROM (SELECT DISTINCT project_id FROM shld_encryption_parts) ep
			WHERE NOT EXISTS (SELECT 1 FROM shld_shamir_migrations m WHERE m.project_id = ep.project_id AND m.success)
			AND NOT EXISTS (SELECT 1 FROM shld_shares s JOIN shld_users u ON s.user_id = u.id
				WHERE u.project_id = ep.project_id AND s.entropy = 'project')
			AND ep.project_id = ?`, p.ID)
		inserted = res.RowsAffected
		return res.Error
	}, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	return inserted, err
}

// A share write that holds the part row when the procedure starts commits
// first; the insert, at READ COMMITTED, then sees its share and skips the
// project. Without the lock, or at REPEATABLE READ, the project is recorded
// as migrated and the share is left under the pre-migration key.
func TestRetireLegacyKey_WaitsForInFlightWrite(t *testing.T) {
	apps := New(t)
	p, part, _ := seedLegacyProject(t, apps, false)
	ctx := context.Background()
	db, err := apps.DB.DB.DB()
	if err != nil {
		t.Fatalf("sql.DB: %v", err)
	}
	blocker, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = blocker.Rollback() }()
	var blockerPID int
	if err := blocker.QueryRowContext(ctx, `SELECT pg_backend_pid()`).Scan(&blockerPID); err != nil {
		t.Fatalf("backend pid: %v", err)
	}
	// The share insert's foreign-key check waits on this, after the guard
	// has taken the part row FOR SHARE.
	if _, err := blocker.ExecContext(ctx, `SELECT 1 FROM shld_users WHERE id = $1 FOR UPDATE`, p.UserID); err != nil {
		t.Fatalf("lock user: %v", err)
	}

	writeDone := make(chan struct{})
	var writeErr error
	go func() {
		defer close(writeDone)
		writeErr = apps.Share.RegisterShare(UserContext(p),
			&share.Share{Secret: "wallet", Entropy: share.EntropyProject, Reference: ptr("wallet-" + p.ID[:8])},
			shareapp.WithEncryptionPart(part))
	}()
	if !dbtest.WaitForLockWait(t, apps.DB, blockerPID, writeDone) {
		t.Fatalf("the write finished before its insert waited: %v", writeErr)
	}
	var writePID int
	if err := apps.DB.Raw(`SELECT pid FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid))`, blockerPID).
		Scan(&writePID).Error; err != nil {
		t.Fatalf("write backend pid: %v", err)
	}

	retireDone := make(chan struct{})
	var inserted int64
	var retireErr error
	go func() {
		defer close(retireDone)
		inserted, retireErr = runRetireLegacyKey(apps, p)
	}()
	if !dbtest.WaitForLockWait(t, apps.DB, writePID, retireDone) {
		t.Error("the procedure did not wait for the write's part row lock")
	}
	if err := blocker.Rollback(); err != nil {
		t.Fatalf("release user: %v", err)
	}
	<-writeDone
	<-retireDone

	if writeErr != nil {
		t.Fatalf("write: %v", writeErr)
	}
	if retireErr != nil {
		t.Fatalf("retire pre-migration key: %v", retireErr)
	}
	if inserted != 0 {
		t.Errorf("migration rows inserted = %d, want 0", inserted)
	}
	assertSharesDecrypt(t, apps, p, part, 1)
}

func readShare(apps Apps, p dbtest.Project, reference string, opts ...shareapp.Option) (string, error) {
	shrs, err := apps.Share.GetKeychainShares(UserContext(p), &reference, opts...)
	if err != nil {
		return "", err
	}
	if len(shrs) != 1 {
		return "", errors.New("not exactly one share")
	}
	return shrs[0].Secret, nil
}

// An unmigrated project with no project share has nothing under its
// pre-migration key, so recording it as migrated moves it onto the current
// reconstruction of its own two parts, the same as a migrated project whose
// key predates key checks.
func TestRetireLegacyKey_ProjectWithoutProjectShares(t *testing.T) {
	for _, withOtherShares := range []bool{false, true} {
		name := "no shares"
		if withOtherShares {
			name = "plain and user-entropy shares"
		}
		t.Run(name, func(t *testing.T) {
			apps := New(t)
			p, part, _ := seedLegacyProject(t, apps, false)
			ctx := ProjectContext(p)
			others := map[string]string{}
			if withOtherShares {
				for entropy, data := range map[string]string{"none": "plain-share", "user": "user-share"} {
					others[shareReference(t, apps, dbtest.InsertShare(t, apps.DB, p, entropy, data))] = data
				}
			}

			if n := retireLegacyKey(t, apps, p); n != 1 {
				t.Fatalf("migration rows inserted = %d, want 1", n)
			}
			for reference, want := range others {
				if got, err := readShare(apps, p, reference); err != nil || got != want {
					t.Errorf("non-project share %s = %q, %v; want %q", reference, got, err, want)
				}
			}
			if _, err := apps.Project.PrepareEncryptionKeyRotation(ctx, part); !errors.Is(err, domainErrors.ErrUnverifiableEncryptionKey) {
				t.Errorf("prepare before any project share: err = %v, want %v", err, domainErrors.ErrUnverifiableEncryptionKey)
			}

			wallet := "wallet-" + p.ID[:8]
			err := apps.Share.RegisterShare(UserContext(p), &share.Share{Secret: "wallet", Entropy: share.EntropyProject, Reference: &wallet},
				shareapp.WithEncryptionPart(part))
			if err != nil {
				t.Fatalf("RegisterShare with the project's part: %v", err)
			}
			if got, err := readShare(apps, p, wallet, shareapp.WithEncryptionPart(part)); err != nil || got != "wallet" {
				t.Errorf("read with the project's part = %q, %v; want %q", got, err, "wallet")
			}
			assertSharesDecrypt(t, apps, p, part, 1)

			otherPart := randomPart(t)
			if _, err := readShare(apps, p, wallet, shareapp.WithEncryptionPart(otherPart)); !errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
				t.Errorf("read with another part: err = %v, want %v", err, domainErrors.ErrInvalidEncryptionPart)
			}
			stray := "stray-" + p.ID[:8]
			err = apps.Share.RegisterShare(UserContext(p), &share.Share{Secret: "x", Entropy: share.EntropyProject, Reference: &stray},
				shareapp.WithEncryptionPart(otherPart))
			if err != nil {
				t.Errorf("write with another part before the project has a key check: %v", err)
			}

			if _, err := apps.Project.PrepareEncryptionKeyRotation(ctx, otherPart); !errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
				t.Errorf("prepare with another part: err = %v, want %v", err, domainErrors.ErrInvalidEncryptionPart)
			}
			if _, err := apps.Project.PrepareEncryptionKeyRotation(ctx, part); !errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
				t.Errorf("prepare while a share under another part exists: err = %v, want %v", err, domainErrors.ErrInvalidEncryptionPart)
			}
			dbtest.Exec(t, apps.DB, `DELETE FROM shld_shares WHERE user_id = ? AND reference = ?`, p.UserID, stray)
			newPart, err := apps.Project.PrepareEncryptionKeyRotation(ctx, part)
			if err != nil {
				t.Fatalf("prepare with the project's part: %v", err)
			}
			err = apps.Share.RegisterShare(UserContext(p), &share.Share{Secret: "x", Entropy: share.EntropyProject, Reference: &stray},
				shareapp.WithEncryptionPart(otherPart))
			if !errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
				t.Errorf("write with another part once the project has a key check: err = %v, want %v", err, domainErrors.ErrInvalidEncryptionPart)
			}
			if committed, err := apps.Project.CommitEncryptionKeyRotation(ctx, part, newPart); err != nil || !committed {
				t.Fatalf("commit: committed = %v, err = %v", committed, err)
			}
			if got, err := readShare(apps, p, wallet, shareapp.WithEncryptionPart(newPart)); err != nil || got != "wallet" {
				t.Errorf("read with the rotated part = %q, %v; want %q", got, err, "wallet")
			}
			for reference, want := range others {
				if got, err := readShare(apps, p, reference); err != nil || got != want {
					t.Errorf("non-project share %s after rotation = %q, %v; want %q", reference, got, err, want)
				}
			}
		})
	}
}

// A project share of an unmigrated project is under the pre-migration key,
// which the current reconstruction does not rebuild: the statement skips such
// a project, soft-deleted shares included, and a success row inserted for it
// anyway leaves the share unreadable with the project's part. Deleting the
// row restores reads only on a process that has not yet seen it, since each
// process caches a project's migrated status once it observes it.
func TestRetireLegacyKey_ProjectWithProjectShare(t *testing.T) {
	apps := New(t)

	t.Run("soft-deleted share", func(t *testing.T) {
		p, _, key := seedLegacyProject(t, apps, false)
		id := insertProjectShare(t, apps, p, key, "wallet")
		dbtest.Exec(t, apps.DB, `UPDATE shld_shares SET deleted_at = CURRENT_TIMESTAMP WHERE id = ?`, id)

		if n := retireLegacyKey(t, apps, p); n != 0 {
			t.Errorf("migration rows inserted = %d, want 0", n)
		}
	})

	t.Run("live share", func(t *testing.T) {
		p, part, key := seedLegacyProject(t, apps, false)
		reference := shareReference(t, apps, insertProjectShare(t, apps, p, key, "wallet"))

		if n := retireLegacyKey(t, apps, p); n != 0 {
			t.Errorf("migration rows inserted = %d, want 0", n)
		}
		if got, err := readShare(apps, p, reference, shareapp.WithEncryptionPart(part)); err != nil || got != "wallet" {
			t.Fatalf("read before a direct insert = %q, %v; want %q", got, err, "wallet")
		}

		row := uuid.NewString()
		dbtest.Exec(t, apps.DB, `INSERT INTO shld_shamir_migrations (id, project_id, success) VALUES (?, ?, true)`, row, p.ID)
		if _, err := readShare(apps, p, reference, shareapp.WithEncryptionPart(part)); !errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
			t.Errorf("read with the project's part after a direct insert: err = %v, want %v", err, domainErrors.ErrInvalidEncryptionPart)
		}

		dbtest.Exec(t, apps.DB, `DELETE FROM shld_shamir_migrations WHERE id = ?`, row)
		if _, err := readShare(apps, p, reference, shareapp.WithEncryptionPart(part)); !errors.Is(err, domainErrors.ErrInvalidEncryptionPart) {
			t.Errorf("read on the same process after deleting the row: err = %v, want %v", err, domainErrors.ErrInvalidEncryptionPart)
		}
		restarted := New(t)
		if got, err := readShare(restarted, p, reference, shareapp.WithEncryptionPart(part)); err != nil || got != "wallet" {
			t.Errorf("read on a restarted process after deleting the row = %q, %v; want %q", got, err, "wallet")
		}
	})
}
