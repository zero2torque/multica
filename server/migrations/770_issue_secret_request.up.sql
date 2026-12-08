-- Secret requests let an agent name the credentials it needs on an issue.
-- The issue page renders a form from these rows; saving the form writes the
-- values into issue_secret (existing contract: write-only, masked reads) and
-- deletes the satisfied requests. Names are not sensitive; values never land
-- in this table.
CREATE TABLE issue_secret_request (
    id UUID PRIMARY KEY,
    issue_id UUID NOT NULL REFERENCES issue(id) ON DELETE CASCADE,
    workspace_id UUID NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
    secret_key TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    requested_by_type TEXT NOT NULL DEFAULT 'member',
    requested_by_id UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (issue_id, secret_key)
);

COMMENT ON TABLE issue_secret_request IS 'Secrets an agent (or member) asked a human to fill in on an issue; rendered as an in-issue form.';
COMMENT ON COLUMN issue_secret_request.secret_key IS 'Env-style secret name, validated by the issue secrets endpoint.';
COMMENT ON COLUMN issue_secret_request.reason IS 'Why the requester needs this secret, shown in the form.';
COMMENT ON COLUMN issue_secret_request.requested_by_type IS 'member or agent; requested_by_id points at user or agent accordingly.';

CREATE INDEX issue_secret_request_workspace_id_idx ON issue_secret_request (workspace_id);
