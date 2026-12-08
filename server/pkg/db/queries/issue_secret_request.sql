-- Requests name secrets an agent needs a human to fill in on the issue.
-- Fulfillment deletes the rows; there is no value column here.

-- name: ListIssueSecretRequests :many
SELECT * FROM issue_secret_request
WHERE issue_id = $1
ORDER BY created_at, secret_key;

-- name: UpsertIssueSecretRequest :exec
INSERT INTO issue_secret_request (
    id, issue_id, workspace_id, secret_key, reason, requested_by_type, requested_by_id
) VALUES (
    sqlc.arg(id), sqlc.arg(issue_id), sqlc.arg(workspace_id), sqlc.arg(secret_key),
    sqlc.arg(reason), sqlc.arg(requested_by_type), sqlc.arg(requested_by_id)
)
ON CONFLICT (issue_id, secret_key) DO UPDATE SET
    -- Keep the first requester and their non-empty reason; a repeat request
    -- for the same key is an idempotent no-op (e.g. an agent retry).
    reason = CASE
        WHEN issue_secret_request.reason = '' THEN EXCLUDED.reason
        ELSE issue_secret_request.reason
    END;

-- name: DeleteIssueSecretRequestsByKeys :exec
DELETE FROM issue_secret_request
WHERE issue_id = $1
  AND secret_key = ANY(@secret_keys::text[]);
