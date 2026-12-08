package handler

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/multica-ai/multica/server/internal/logger"
	db "github.com/multica-ai/multica/server/pkg/db/generated"
	"github.com/multica-ai/multica/server/pkg/dbid"
)

// Secret requests are the agent's side of the per-issue secrets feature: a
// running agent names the credentials it needs, the issue page renders a form
// from the pending requests, and saving values through the existing
// issue-secrets endpoint removes the satisfied requests. Requests carry key
// names and a reason only — never a value.

const maxIssueSecretRequestReasonBytes = 2000

// IssueSecretRequestResponse is the rendered request in GET/PUT
// /api/issues/{id}/secrets (auxiliary, so failures to list it degrade to an
// empty list rather than failing the secrets read).
type IssueSecretRequestResponse struct {
	Key             string `json:"key"`
	Reason          string `json:"reason,omitempty"`
	RequestedByType string `json:"requested_by_type,omitempty"`
	CreatedAt       string `json:"created_at"`
}

// CreateIssueSecretRequestsRequest asks a human to fill the listed secrets in
// on the issue. Repeat requests for the same key are idempotent.
type CreateIssueSecretRequestsRequest struct {
	Keys   []string `json:"keys"`
	Reason string   `json:"reason"`
}

type CreateIssueSecretRequestsResponse struct {
	IssueID    string   `json:"issue_id"`
	Requested  []string `json:"requested"`
	AlreadySet []string `json:"already_set"`
}

// issueSecretRequestResponses lists pending requests, dropping keys that
// already have a stored value: a filled secret needs no form field even when
// the request row has not been cleaned up yet.
func (h *Handler) issueSecretRequestResponses(ctx context.Context, issueID pgtype.UUID, values map[string]string) ([]IssueSecretRequestResponse, error) {
	rows, err := h.Queries.ListIssueSecretRequests(ctx, issueID)
	if err != nil {
		return nil, err
	}
	out := make([]IssueSecretRequestResponse, 0, len(rows))
	for _, row := range rows {
		if _, set := values[row.SecretKey]; set {
			continue
		}
		out = append(out, IssueSecretRequestResponse{
			Key:             row.SecretKey,
			Reason:          row.Reason,
			RequestedByType: row.RequestedByType,
			CreatedAt:       row.CreatedAt.Time.UTC().Format(time.RFC3339),
		})
	}
	return out, nil
}

// CreateIssueSecretRequests records that the actor needs the given secrets on
// this issue. Agents call it through `multica issue secret request`; members
// may too. Keys already present in the issue's secrets are reported in
// already_set instead of becoming requests, so the form never asks for a value
// that exists.
func (h *Handler) CreateIssueSecretRequests(w http.ResponseWriter, r *http.Request) {
	issue, ok := h.loadIssueForUser(w, r, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	if _, ok := h.issueSecretMember(w, r, issue); !ok {
		return
	}
	actorType, actorID := h.resolveActor(r, requestUserID(r), uuidToString(issue.WorkspaceID))

	var req CreateIssueSecretRequestsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	reason := strings.TrimSpace(sanitizeNullBytes(req.Reason))
	if len(reason) > maxIssueSecretRequestReasonBytes {
		writeError(w, http.StatusBadRequest, "reason is too long")
		return
	}

	seen := make(map[string]bool, len(req.Keys))
	keys := make([]string, 0, len(req.Keys))
	for _, key := range req.Keys {
		key = strings.TrimSpace(key)
		if key == "" {
			writeError(w, http.StatusBadRequest, "keys must not be empty")
			return
		}
		if seen[key] {
			continue
		}
		if err := validateIssueSecretEntry(key, ""); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		seen[key] = true
		keys = append(keys, key)
	}
	if len(keys) == 0 {
		writeError(w, http.StatusBadRequest, "keys is required")
		return
	}
	if len(keys) > maxIssueSecretKeys {
		writeError(w, http.StatusBadRequest, "too many keys")
		return
	}

	existing, err := h.issueSecretValuesByID(r.Context(), issue.ID)
	if err != nil {
		slog.Warn("load issue secrets failed",
			append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
		writeError(w, http.StatusInternalServerError, "failed to read issue secrets")
		return
	}

	requested := make([]string, 0, len(keys))
	alreadySet := make([]string, 0)
	for _, key := range keys {
		if _, ok := existing[key]; ok {
			alreadySet = append(alreadySet, key)
			continue
		}
		requested = append(requested, key)
	}
	sort.Strings(alreadySet)

	if len(requested) > 0 {
		tx, err := h.TxStarter.Begin(r.Context())
		if err != nil {
			slog.Error("issue_secret_request create: begin tx failed",
				append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
			writeError(w, http.StatusInternalServerError, "failed to create secret request")
			return
		}
		defer tx.Rollback(r.Context())
		qtx := h.Queries.WithTx(tx)
		for _, key := range requested {
			if err := qtx.UpsertIssueSecretRequest(r.Context(), db.UpsertIssueSecretRequestParams{
				ID:              dbid.NewV7(),
				IssueID:         issue.ID,
				WorkspaceID:     issue.WorkspaceID,
				SecretKey:       key,
				Reason:          reason,
				RequestedByType: actorType,
				RequestedByID:   parseUUID(actorID),
			}); err != nil {
				slog.Warn("upsert issue secret request failed",
					append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID), "key", key)...)
				writeError(w, http.StatusInternalServerError, "failed to create secret request")
				return
			}
		}
		if err := tx.Commit(r.Context()); err != nil {
			slog.Error("issue_secret_request create: tx commit failed",
				append(logger.RequestAttrs(r), "error", err, "issue_id", uuidToString(issue.ID))...)
			writeError(w, http.StatusInternalServerError, "failed to create secret request")
			return
		}
	}

	writeJSON(w, http.StatusOK, CreateIssueSecretRequestsResponse{
		IssueID:    uuidToString(issue.ID),
		Requested:  requested,
		AlreadySet: alreadySet,
	})
}
