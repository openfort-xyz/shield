---
name: verify-key-rotation
description: Model-check and database-test Shield's project key rotation (encryption key, API key and API secret). Use after any change to the encryption factory, `project.SplitKey`/`ReconstructKey`, share persistence (sharerepo Create/Update/UpdateProjectEncryption), projectapp/projectrepo rotation code, projectsvc API-key or API-secret rotation or cache, the project authenticator, or the rotate-* routes and middleware.
---

# Verify key rotation

Two promises protect wallets here:

1. **No undecryptable share.** Every stored project-entropy share decrypts
   under the project's current key. Breaking it loses wallets.
2. **No stranded client.** A client that keeps what Shield sent it can always
   reach the current encryption key and authenticate with the current API key
   and API secret, even when responses are lost. Breaking it locks a project out.

`formal/rotation/Rotation.tla` checks both over every interleaving of share
writers, stale parts and sessions, rotations, expiry and lost responses. The database tests check the Go code against real Postgres.

## Does my change touch the verified code?

It does if it changes any function in the coverage record below, or the order
of the database statements inside them.

## Run

```bash
# Model: baseline must pass, every mutant must violate its invariant.
JAVA=/opt/homebrew/opt/openjdk@17/bin/java formal/rotation/run.sh

# Database tests (Postgres 16 in Docker).
docker run -d --rm --name shield-test-pg -e POSTGRES_PASSWORD=password -e POSTGRES_DB=shield -p 55432:5432 postgres:16
export DB_HOST=localhost DB_PORT=55432 DB_USER=postgres DB_PASS=password DB_NAME=shield DB_SSL_MODE=disable
go run cmd/main.go db migrate
go test -race -count=1 ./internal/adapters/repositories/sql/... ./internal/applications/apptest/ ./di/ ./internal/core/domain/project/ ./internal/core/services/projectsvc/
docker stop shield-test-pg
```

`run.sh` downloads `tla2tools.jar` v1.7.4 and verifies its SHA-256. It takes
about 3 minutes. Expected output: one `PASS baseline` line with the final
state count and `0 states left on queue`, and eight `PASS Mut... violates ...` lines.

## Reading a failure

- **Baseline fails with a trace:** the design admits a bad interleaving. Read
  the trace as steps in the code's words (WriterRead = a share write
  reconstructed its key; RotCommit = a rotation commit; and so on, see the
  record below). Fix the design or the code. Never weaken an invariant or the
  model to make it pass.
- **A mutant passes:** the model no longer detects that bug. Usually the
  model drifted from the code; fix the model.
- **A database test fails:** the Go code broke the promise the model assumes.
  `TestPartRowLockSemantics` failing means Postgres no longer behaves as the
  guard assumes; the whole design depends on it.

## Coverage record

| Model action / property | Code |
| --- | --- |
| `KeyAccepted` (key check) | `encryption.RebuildKey`, `cypher.VerifyKeyCheck` |
| `WriterRead` | `encryption.RebuildKey` through `shareapp.rebuildKey` (callers `RegisterShare`, `UpdateShare`) |
| `WriterPersist`, `GuardPasses` | `sharerepo.checkGuard`; `Create`, `Update`, `UpdateProjectEncryption` |
| `RotPrepare` (incl. legacy backfill) | `projectapp.PrepareEncryptionKeyRotation`, `projectapp.verifiedCurrentKey` (refuses legacy keys with no share), `projectrepo.PrepareEncryptionKeyRotation`, `projectrepo.CheckCredentials` |
| `RotCommit` | `projectapp.CommitEncryptionKeyRotation`, `projectrepo.CommitEncryptionKeyRotation`, `projectrepo.updateSecrets`, `projectrepo.CheckCredentials`, `projectrepo.lockRotationState` |
| `PendingExpires` | `rotationPendingTTL`, `pending_expires_at` |
| `ApiPrepare` (atomic: the key and secret are re-checked under the project row lock) | `projectsvc.PrepareAPIKeyRotation`, `project.StillCurrent`, `project.SecretMatches`, `projectrepo.SetPendingAPIKey`, `projectrepo.lockProject`; `TestAPIKeyRotationPrepare_RacingSecretCommit_RejectsRevokedSecret` |
| `ApiCommit` (atomic: the secret is re-checked under the project row lock) | `authmdw.AuthenticateAPIKeyRotationCommit`, `projauth.NewPendingProjectAuthenticator`, `projectsvc.CommitAPIKeyRotation`, `projectrepo.CommitAPIKeyRotation`, `projectrepo.lockProject`; `TestAPIKeyRotationCommit_RacingSecretCommit_RejectsRevokedSecret` |
| `SecPrepare` (atomic: the key and secret are re-checked under the project row lock) | `projectsvc.PrepareAPISecretRotation`, `project.StillCurrent`, `projectrepo.SetPendingAPISecret`, `projectrepo.lockProject`; `TestAPISecretRotation_PrepareWithRevokedSecretRefused` |
| `SecCommit` | `authmdw.AuthenticateAPISecretRotationCommit`, `projauth.NewPendingSecretProjectAuthenticator`, `projectsvc.CommitAPISecretRotation`, `projectrepo.CommitAPISecretRotation`, `projectrepo.lockProject` |
| `SecPendingExpires` | `rotationPendingTTL`, `pending_api_secret_expires_at` |
| Client `ck`/`cpend`, `cs`/`cpendSec` | A caller that keeps its current credential until a commit is confirmed, holds the pending one alongside it, and drops the pending one only when Shield refuses its commit |
| Not modeled (DB tests instead) | share entropy changes racing a commit (`projectrepo.listProjectShares` FOR UPDATE OF s; `TestCommitEncryptionKeyRotation_UnguardedWriterNotOverwritten`); duplicate part rows (`TestGuardedWrites_DuplicatePartRows`); a write under a migrated key without a check persists with any part unless a check stored since rejects its key, and no share write stores a check (`sharerepo.checkGuard`; `TestLegacyKey_WrongPartWrites`, `TestGuardedWrites_KeyCheckStoredSince`, `TestLegacyKey_ShareWritesStoreNoKeyCheck`, `TestLegacyKey_UnmigratedWriteStoresNoKeyCheck`); key registration inserting no second part row (`projectrepo.SetEncryptionKey` under the project row lock; `TestSetEncryptionKey_RacingRegistrationStoresNoSecondKey`); bulk project encryption writing only shares unchanged since read (`sharerepo.UpdateProjectEncryption`; `TestEncryptProjectShares_ConcurrentUpdateNotOverwritten`); a write under a pre-migration key aborting once the project is migrated (`sharerepo.checkGuard`; `TestGuardedWrites_PreMigrationKey`, `TestGuardedWrites_PreMigrationKeyWaitsForMigration`, `TestLegacyKey_WriteRacingMigrationIsNotPersisted`); share reads and writes never migrating a project (`TestLegacyKey_WrongPartReadLeavesSharesUnchanged`, `TestProjectKey_ReadsAndWritesKeepMigrationStatus`); key registration recording the migration in its own transaction (`projectrepo.SetEncryptionKey`; `TestRegisterEncryptionKey_FailedStatusWriteStoresNoKey`); `ImportShare` refusing project entropy; `shareapp.migrateToKeychainIfRequired` (`TestKeychainMigration_DuringRotation_KeepsRotatedCiphertext`); cache re-population across an eviction (`TestService_GetByAPIKey_DoesNotRecacheAcrossEviction`); prepare with a revoked key (`TestAPIKeyRotation_PrepareWithRevokedKeyRefused`, `TestAPISecretRotation_PrepareWithRevokedKeyRefused`); the pending secret refused off the commit route and both rotations interleaved over HTTP (`TestAPISecretRotation_HTTP`, `TestAPISecretRotation_HTTP_InterleavedWithAPIKey`); secrets never logged (`TestAPISecretRotation_SecretsNeverLogged`); encryption-key rotation and `DELETE /project` refusing a key or secret that a credential commit replaced while they waited (`projectrepo.CheckCredentials`, `projectrepo.HardDelete`; `TestEncryptionKeyRotationPrepare_RacingSecretCommit_RejectsRevokedSecret`, `TestEncryptionKeyRotationCommit_RacingSecretCommit_RejectsRevokedSecret`, `TestDeleteProject_RacingSecretCommit_RejectsRevokedSecret`); provider writes and key registration re-checking the key and secret under the project row lock in the write's own transaction, including a request whose body arrives after the commit returned (`providerrepo.checked`, `projectrepo.SetEncryptionKey`; `TestProviderWrites_RacingSecretCommit_RejectsRevokedSecret`, `TestUpdateProvider_StalledAcrossSecretCommit_RejectsRevokedSecret`, `TestAddProviders_StalledAcrossSecretCommit_RejectsRevokedSecret`, `TestRegisterEncryptionKey_RacingSecretCommit_RejectsRevokedSecret`); a disable or delete landing while those writes wait refuses them with `403 PJ_DISABLED` or `404 PJ_NOT_FOUND` (`projectrepo.readLive`; `TestProjectWrites_RacingDisable_RefuseDisabledProject`, `TestEncryptionKeyRotation_RacingDelete_ReturnsNotFound`); every API-secret and user route re-checking the credentials and project state after reading the body, so a request that held its body across a key or secret commit, a disable or a delete is refused (`authmdw.readBodyThenRecheck`, `projauth.Authenticator.Authenticate`; `TestStalledBody_CheckedAfterBodyIsRead`, `TestBadCredentials_AnsweredBeforeBody`, `TestLargeAllowedBody_ReachesHandler`); enabling 2FA and every provider write refusing a key or secret replaced while it waited (`projectrepo.Update2FA`; `TestProjectWrites_QueuedBehindCredentialCommit_RejectRevokedCredential`); provider requests writing all their rows in one transaction, and provider creates serialized per project so one of concurrent same-type adds wins (`providerrepo.Create`, `projectrepo.CheckCredentialsSerialized`; `TestProviderMultiWrites_AreAtomic`, `TestAddProviders_Concurrent_OneWins`); a disabled project (`disabled_at`): every route but `DELETE /project` refuses it with `403 PJ_DISABLED`, the rotation commits included, and a refused commit changes no credential, so a caller that keeps its pending value while disabled finishes the rotation after re-enable (`TestProjectDisable_HTTP`, `TestProjectDisable_HTTP_PendingRotationSurvives`) |
| Not covered | the 60 s API-key cache on other replicas (documented) |

Bounds: 2 writers, 4 keys of each kind, 3 API secrets. Projects whose key is not migrated
are refused by prepare and commit (`EC_NOT_MIGRATED`), Shield does not
migrate them, and they are outside the model.

## Sync

Model confirmed against the code at: `e3f46adedbef2e87000bfcd1daef5c7e4d1fd0fd`

Move this commit forward only after you confirm that the model still
describes the code at the new commit: read the diff of every covered
function, update the model if the behaviour changed, and run both checks.
