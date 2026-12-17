package repositories

import (
	"context"
	"time"
)

// EncryptionPartsRepository holds short-lived secrets: encryption sessions,
// OTPs and recovery-change grants. Get and Delete return ErrDataInDBNotFound
// for a key that is missing or expired, and of concurrent Deletes of one key
// exactly one succeeds.
type EncryptionPartsRepository interface {
	Get(ctx context.Context, key string) (string, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	Delete(ctx context.Context, key string) error
}
