-- Per-issue secrets: values a human enters on an issue for the agent runs
-- that work on it (for example a Worker secret the deploy task must set),
-- injected into the task env at claim time.
--
-- Same storage contract as agent.custom_env (see server/internal/agentsecret):
-- when secrets_sealed is present it is authoritative and secrets holds the
-- inert placeholder '{}', so a binary that predates this feature reads an
-- empty map rather than ciphertext.
CREATE TABLE issue_secret (
    issue_id UUID PRIMARY KEY REFERENCES issue(id) ON DELETE CASCADE,
    workspace_id UUID NOT NULL REFERENCES workspace(id) ON DELETE CASCADE,
    secrets JSONB NOT NULL DEFAULT '{}'::jsonb,
    secrets_sealed BYTEA,
    updated_by UUID REFERENCES "user"(id) ON DELETE SET NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

COMMENT ON TABLE issue_secret IS
    'Secrets entered on an issue; injected into the env of agent runs for that issue.';
COMMENT ON COLUMN issue_secret.secrets_sealed IS
    'AES-256-GCM sealed secrets JSON (agentsecret v1). Authoritative when non-NULL; secrets then holds ''{}''.';

CREATE INDEX issue_secret_workspace_id_idx ON issue_secret (workspace_id);
