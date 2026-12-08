-- Queries for per-issue secrets (migration 769). The secrets column is
-- written as a codec pair by the API handler (issue_secrets.go), which is the
-- only write path; reads outside the codec helpers see the placeholder.

-- name: GetIssueSecrets :one
SELECT issue_id, workspace_id, secrets, secrets_sealed, updated_by, updated_at
FROM issue_secret
WHERE issue_id = @issue_id;

-- name: UpsertIssueSecrets :one
INSERT INTO issue_secret (issue_id, workspace_id, secrets, secrets_sealed, updated_by, updated_at)
VALUES (@issue_id, @workspace_id, @secrets, sqlc.narg('secrets_sealed')::bytea, @updated_by, now())
ON CONFLICT (issue_id) DO UPDATE
SET secrets = EXCLUDED.secrets,
    secrets_sealed = EXCLUDED.secrets_sealed,
    updated_by = EXCLUDED.updated_by,
    updated_at = now()
RETURNING issue_id, workspace_id, secrets, secrets_sealed, updated_by, updated_at;

-- name: DeleteIssueSecrets :exec
DELETE FROM issue_secret WHERE issue_id = @issue_id;

-- Queries for `agent_secrets encrypt|reencrypt|decrypt`, same contract as the
-- agent columns: every write is conditional on the row still holding what was
-- read.

-- name: ListIssueSecretBatch :many
SELECT issue_id, workspace_id, secrets, secrets_sealed
FROM issue_secret
WHERE issue_id > @after_id
ORDER BY issue_id
LIMIT @batch_size;

-- name: SealIssueSecrets :execrows
UPDATE issue_secret SET secrets = '{}'::jsonb, secrets_sealed = @sealed::bytea
WHERE issue_id = @id AND secrets_sealed IS NULL AND secrets = @expected::jsonb;

-- name: UnsealIssueSecrets :execrows
UPDATE issue_secret SET secrets = @plain::jsonb, secrets_sealed = NULL
WHERE issue_id = @id AND secrets_sealed = @expected_sealed::bytea;

-- name: ResealIssueSecrets :execrows
UPDATE issue_secret SET secrets_sealed = @sealed::bytea
WHERE issue_id = @id AND secrets_sealed = @expected_sealed::bytea;
