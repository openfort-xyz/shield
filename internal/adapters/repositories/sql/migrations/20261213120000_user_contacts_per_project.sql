-- +goose NO TRANSACTION
-- Bind OTP contacts per project instead of per external user ID.
--
-- Each existing binding is copied into every project that has sent that user
-- an OTP: a binding is kept only after a successful send, and every such send
-- left a shld_notifications row. Bindings with no notification are dropped;
-- those users bind again on their next OTP.
--
-- project_id stays nullable so the previous release, which inserts without
-- it, keeps working during a rolling update. Lookups ignore rows without a
-- project.
--
-- NO TRANSACTION so the unique index builds CONCURRENTLY and writes stay
-- open. Every statement is idempotent, so a re-run after an interruption is
-- safe. The backfill and cleanup are one INSERT ... SELECT and one DELETE
-- that take row locks only; the FK is added NOT VALID and then validated,
-- which does not block writes.

-- +goose Up
ALTER TABLE shld_user_contacts ADD COLUMN IF NOT EXISTS project_id VARCHAR(36);

DROP INDEX CONCURRENTLY IF EXISTS uk_user_contacts_project_user;
CREATE UNIQUE INDEX CONCURRENTLY uk_user_contacts_project_user ON shld_user_contacts(project_id, external_user_id);

ALTER TABLE shld_user_contacts DROP CONSTRAINT IF EXISTS uk_external_user_id;

INSERT INTO shld_user_contacts (project_id, external_user_id, email, phone)
SELECT n.project_id, c.external_user_id, c.email, c.phone
FROM shld_user_contacts c
JOIN (SELECT DISTINCT project_id, external_user_id FROM shld_notifications) n
  ON n.external_user_id = c.external_user_id
WHERE c.project_id IS NULL
ON CONFLICT (project_id, external_user_id) DO NOTHING;

DELETE FROM shld_user_contacts WHERE project_id IS NULL;

-- +goose StatementBegin
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_user_contacts_project') THEN
        ALTER TABLE shld_user_contacts ADD CONSTRAINT fk_user_contacts_project
            FOREIGN KEY (project_id) REFERENCES shld_projects(id) ON DELETE CASCADE NOT VALID;
    END IF;
END $$;
-- +goose StatementEnd

ALTER TABLE shld_user_contacts VALIDATE CONSTRAINT fk_user_contacts_project;

-- +goose Down
ALTER TABLE shld_user_contacts DROP CONSTRAINT IF EXISTS fk_user_contacts_project;
DELETE FROM shld_user_contacts c
USING shld_user_contacts keep
WHERE keep.external_user_id = c.external_user_id AND keep.id < c.id;
DROP INDEX CONCURRENTLY IF EXISTS uk_user_contacts_project_user;
ALTER TABLE shld_user_contacts DROP COLUMN IF EXISTS project_id;
ALTER TABLE shld_user_contacts ADD CONSTRAINT uk_external_user_id UNIQUE (external_user_id);
