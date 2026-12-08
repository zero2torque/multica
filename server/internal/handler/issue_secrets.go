package handler

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/logger"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/dbid"
)

// Per-issue secrets are the credentials an issue needs from a human — for
// example a Worker secret the deploy task must set. A human enters them on
// the issue; every agent task for that issue sees them in its env at claim
// time (daemon.go), so the value never has to be pasted into the issue text,
// a comment, or the repo.
//
// Values are write-only over the API: GET returns the key names with every
// value masked, exactly like the agent env screen's masked round-trip, and
// there is no reveal endpoint. Any workspace member who can see the issue may
// edit the map; agents are rejected. Storage uses the same sealed-column
// contract as agent.custom_env (agentsecret.FieldIssueSecrets), the same ****
// sentinel for preservation, and the same audit-before-commit rule.

const (
	issueSecretActivityUpdated = "issue_secret_updated"

	maxIssueSecretKeys       = 100
	maxIssueSecretKeyLen     = 128
	maxIssueSecretValueBytes = 16384
)

var issueSecretKeyRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// issueSecretReservedKeys mirrors the daemon's isBlockedEnvKey: the daemon
// strips these from the task env before launch, so accepting them here would
// silently drop the value at run time. Keep the two lists in sync.
var issueSecretReservedKeys = map[string]bool{
	"HOME": true, "PATH": true, "USER": true, "SHELL": true, "TERM": true,
	"TMPDIR": true, "TMP": true, "TEMP": true,
	"CODEX_HOME": true, "REASONIX_STATE_HOME": true, "CURSOR_DATA_DIR": true,
	"CURSOR_MCP_AUTH_SOURCE": true, "OPENCLAW_CONFIG_PATH": true, "OPENCLAW_INCLUDE_ROOTS": true,
}

// IssueSecretsResponse is the wire shape for GET/PUT /api/issues/{id}/secrets.
// Values are always masked with envSentinel; real values never leave the
// server through this API. Requests lists the pending secret requests the
// issue page renders as a form.
type IssueSecretsResponse struct {
	IssueID   string                       `json:"issue_id"`
	Secrets   map[string]string            `json:"secrets"`
	Requests  []IssueSecretRequestResponse `json:"requests,omitempty"`
	UpdatedAt *string                      `json:"updated_at,omitempty"`
}

// UpdateIssueSecretsRequest replaces the issue's secret map wholesale. Same
// **** semantics as the agent env endpoint: value equal to the sentinel keeps
// the existing value for that key, and a key absent from the map is removed.
type UpdateIssueSecretsRequest struct {
	Secrets map[string]string `json:"secrets"`
}

func validateIssueSecretEntry(key, value string) error {
	if len(key) > maxIssueSecretKeyLen || !issueSecretKeyRE.MatchString(key) {
		return fmt.Errorf("secret name %q must match ^[A-Za-z_][A-Za-z0-9_]*$ and be at most %d characters", key, maxIssueSecretKeyLen)
	}
	upper := strings.ToUpper(key)
	if strings.HasPrefix(upper, "MULTICA_") || issueSecretReservedKeys[upper] {
		return fmt.Errorf("secret name %q is reserved by the runtime", key)
	}
	if len(value) > maxIssueSecretValueBytes {
		return fmt.Errorf("secret %q must be at most %d bytes", key, maxIssueSecretValueBytes)
	}
	if strings.ContainsRune(value, '\x00') {
		return fmt.Errorf("secret %q contains a NUL byte", key)
	}
	return nil
}

// maskedIssueSecrets renders the key names with every value replaced by the
// sentinel; the real values never leave the server through this path.
func maskedIssueSecrets(values map[string]string) map[string]string {
	out := make(map[string]string, len(values))
	for k := range values {
		out[k] = envSentinel
	}
	return out
}

func (h *Handler) issueSecretMember(w http.ResponseWriter, r *http.Request, issue db.Issue) (db.Member, bool) {
	return h.requireWorkspaceRole(w, r, uuidToString(issue.WorkspaceID), "issue not found", "owner", "admin", "member")
}

// GetIssueSecrets returns the issue's secret names with masked values. Any
// workspace member who can see the issue may read the names; no value is ever
// returned.
func (h *Handler) GetIssueSecrets(w http.ResponseWriter, r *http.Request) {
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	if _, ok := h.issueSecretMember(w, r, issue); !ok {
		return
	}

	values, err := h.issueSecretValuesByID(r.Context(), issue.ID)
	if err != nil {
		slog.Warn("load issue secrets failed",
			append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		writeError(w, http.StatusInternalServerError, "failed to read issue secrets")
		return
	}

	resp := IssueSecretsResponse{
		IssueID: uuidToString(issue.ID),
		Secrets: maskedIssueSecrets(values),
	}
	if requests, err := h.issueSecretRequestResponses(r.Context(), issue.ID, values); err != nil {
		slog.Warn("list issue secret requests failed",
			append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
	} else {
		resp.Requests = requests
	}
	if row, err := h.Queries.GetIssueSecrets(r.Context(), issue.ID); err == nil && row.UpdatedAt.Valid {
		ts := row.UpdatedAt.Time.UTC().Format("2006-01-02T15:04:05Z07:00")
		resp.UpdatedAt = &ts
	}
	writeJSON(w, http.StatusOK, resp)
}

// UpdateIssueSecrets replaces an issue's secret map wholesale. Any workspace
// member who can see the issue may edit it, but values stay write-only; agent
// actors are rejected so a running agent cannot rewrite the secrets its own
// run is about to use. Persist + audit share one transaction, like the agent
// env endpoint, and the audit row names keys only.
func (h *Handler) UpdateIssueSecrets(w http.ResponseWriter, r *http.Request) {
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	member, ok := h.issueSecretMember(w, r, issue)
	if !ok {
		return
	}
	workspaceID := uuidToString(issue.WorkspaceID)
	actorType, _ := h.resolveActor(r, requestUserID(r), workspaceID)
	if actsAsAgent(r, actorType) {
		writeError(w, http.StatusForbidden, "agents may not manage issue secrets")
		return
	}

	var req UpdateIssueSecretsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Secrets == nil {
		req.Secrets = map[string]string{}
	}
	if len(req.Secrets) > maxIssueSecretKeys {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("an issue cannot have more than %d secrets", maxIssueSecretKeys))
		return
	}
	for key, value := range req.Secrets {
		if value == envSentinel {
			continue // preserve-existing marker, validated against the stored map
		}
		if err := validateIssueSecretEntry(key, value); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	existing, err := h.issueSecretValuesByID(r.Context(), issue.ID)
	if err != nil {
		slog.Warn("load issue secrets failed",
			append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		writeError(w, http.StatusInternalServerError, "failed to read issue secrets")
		return
	}
	merged, audit := mergeAgentEnv(existing, req.Secrets)
	if len(merged) > maxIssueSecretKeys {
		writeError(w, http.StatusBadRequest, fmt.Sprintf("an issue cannot have more than %d secrets", maxIssueSecretKeys))
		return
	}

	secretBytes, err := json.Marshal(merged)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encode issue secrets")
		return
	}
	secretBytes, sealedBytes, err := h.sealIssueSecrets(issue.WorkspaceID, secretBytes)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to encrypt issue secrets")
		return
	}

	tx, err := h.TxStarter.Begin(r.Context())
	if err != nil {
		slog.Error("issue_secrets update: begin tx failed",
			append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		writeError(w, http.StatusInternalServerError, "failed to update issue secrets")
		return
	}
	defer tx.Rollback(r.Context())
	qtx := h.Queries.WithTx(tx)

	if len(merged) == 0 {
		if err := qtx.DeleteIssueSecrets(r.Context(), issue.ID); err != nil {
			slog.Warn("delete issue secrets failed",
				append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
			writeError(w, http.StatusInternalServerError, "failed to update issue secrets")
			return
		}
	} else {
		if _, err := qtx.UpsertIssueSecrets(r.Context(), db.UpsertIssueSecretsParams{
			IssueID:       issue.ID,
			WorkspaceID:   issue.WorkspaceID,
			Secrets:       secretBytes,
			SecretsSealed: sealedBytes,
			UpdatedBy:     member.UserID,
		}); err != nil {
			slog.Warn("upsert issue secrets failed",
				append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
			writeError(w, http.StatusInternalServerError, "failed to update issue secrets")
			return
		}
		// A key that now has a value satisfies any pending request for it.
		if err := qtx.DeleteIssueSecretRequestsByKeys(r.Context(), db.DeleteIssueSecretRequestsByKeysParams{
			IssueID:    issue.ID,
			SecretKeys: sortedKeys(merged),
		}); err != nil {
			slog.Warn("delete fulfilled issue secret requests failed",
				append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
			writeError(w, http.StatusInternalServerError, "failed to update issue secrets")
			return
		}
	}

	details, _ := json.Marshal(map[string]any{
		"issue_id":       uuidToString(issue.ID),
		"added_keys":     audit.added,
		"removed_keys":   audit.removed,
		"changed_keys":   audit.changed,
		"preserved_keys": audit.preserved,
	})
	if _, err := qtx.CreateActivity(r.Context(), db.CreateActivityParams{
		ID:          dbid.NewV7(),
		WorkspaceID: issue.WorkspaceID,
		IssueID:     issue.ID,
		ActorType:   pgtype.Text{String: actorType, Valid: true},
		ActorID:     parseUUID(uuidToString(member.UserID)),
		Action:      issueSecretActivityUpdated,
		Details:     details,
	}); err != nil {
		slog.Error("issue_secret_updated audit write failed; rolling back update",
			append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		writeError(w, http.StatusInternalServerError, "audit log write failed; issue secret update rolled back")
		return
	}

	if err := tx.Commit(r.Context()); err != nil {
		slog.Error("issue_secrets update: tx commit failed",
			append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		writeError(w, http.StatusInternalServerError, "failed to update issue secrets")
		return
	}

	resp := IssueSecretsResponse{
		IssueID: uuidToString(issue.ID),
		Secrets: maskedIssueSecrets(merged),
	}
	if requests, err := h.issueSecretRequestResponses(r.Context(), issue.ID, merged); err != nil {
		slog.Warn("list issue secret requests failed",
			append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
	} else {
		resp.Requests = requests
	}
	writeJSON(w, http.StatusOK, resp)
}
