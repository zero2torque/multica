package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/multica-ai/multica/server/internal/util"
)

func TestValidateIssueSecretEntry(t *testing.T) {
	cases := []struct {
		name    string
		key     string
		value   string
		wantErr bool
	}{
		{"uppercase name", "DASHBOARD_PASSWORD", "hunter2", false},
		{"mixed case name", "Exoclick_Token", "x", false},
		{"leading underscore", "_TOKEN", "x", false},
		{"starts with digit", "1TOKEN", "x", true},
		{"hyphen", "API-KEY", "x", true},
		{"dot", "API.KEY", "x", true},
		{"too long", strings.Repeat("A", maxIssueSecretKeyLen+1), "x", true},
		{"multica prefix", "MULTICA_WORKSPACE_ID", "x", true},
		{"lowercase multica prefix", "multica_token", "x", true},
		{"reserved PATH", "PATH", "x", true},
		{"reserved path lowercase", "path", "x", true},
		{"reserved HOME", "HOME", "x", true},
		{"reserved CURSOR_MCP_AUTH_SOURCE", "CURSOR_MCP_AUTH_SOURCE", "x", true},
		{"value too long", "TOKEN", strings.Repeat("x", maxIssueSecretValueBytes+1), true},
		{"nul byte", "TOKEN", "a\x00b", true},
		{"empty value allowed", "TOKEN", "", false},
		{"multiline value allowed", "TLS_KEY", "-----BEGIN-----\nabc\n-----END-----", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateIssueSecretEntry(tc.key, tc.value)
			if (err != nil) != tc.wantErr {
				t.Fatalf("validateIssueSecretEntry(%q, len=%d) err = %v; wantErr %v", tc.key, len(tc.value), err, tc.wantErr)
			}
		})
	}
}

func issueSecretsRequest(t *testing.T, userID, method, issueID string, body any) *http.Request {
	t.Helper()
	req := withURLParam(newRequestAs(userID, method, "/api/issues/"+issueID+"/secrets", body), "id", issueID)
	return req
}

// TestIssueSecrets_RoundTripAndPermissions drives the real handlers against
// the test database: masked reads, member-wide edit rights, the ****
// preservation rule, agent-actor rejection, and the audit trail.
func TestIssueSecrets_RoundTripAndPermissions(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()

	issueID := createMetadataTestIssue(t, "Issue secrets round-trip")
	assigneeID := createPermissionTestMember(t, "issue-secrets-assignee@multica.test")
	if _, err := testPool.Exec(ctx,
		`UPDATE issue SET assignee_type = 'member', assignee_id = $1 WHERE id = $2`, assigneeID, issueID); err != nil {
		t.Fatalf("assign issue: %v", err)
	}
	strangerID := createPermissionTestMember(t, "issue-secrets-stranger@multica.test")

	// Any workspace member may edit, even without owner/admin rights or a
	// relationship to the issue; the response still masks every value.
	w := httptest.NewRecorder()
	testHandler.UpdateIssueSecrets(w, issueSecretsRequest(t, strangerID, http.MethodPut, issueID, map[string]any{
		"secrets": map[string]string{"DASHBOARD_PASSWORD": "first-write"},
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("member PUT: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "first-write") {
		t.Fatalf("PUT response leaked a secret value: %s", w.Body.String())
	}

	// Another member overwrites the map; the response masks every value.
	w = httptest.NewRecorder()
	testHandler.UpdateIssueSecrets(w, issueSecretsRequest(t, assigneeID, http.MethodPut, issueID, map[string]any{
		"secrets": map[string]string{
			"DASHBOARD_PASSWORD": "hunter2",
			"EXOCLICK_API_TOKEN": "tok-live-1234",
		},
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("assignee PUT: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "hunter2") || strings.Contains(w.Body.String(), "tok-live-1234") {
		t.Fatalf("PUT response leaked a secret value: %s", w.Body.String())
	}
	var putResp IssueSecretsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &putResp); err != nil {
		t.Fatalf("decode PUT response: %v", err)
	}
	if putResp.Secrets["DASHBOARD_PASSWORD"] != envSentinel || putResp.Secrets["EXOCLICK_API_TOKEN"] != envSentinel {
		t.Fatalf("PUT response must mask values, got %v", putResp.Secrets)
	}

	// On disk the row exists. The test server runs without a data key, so
	// the codec falls back to the plaintext column with no sealed sibling —
	// the same contract the agent env tests assert.
	var plain string
	var sealed []byte
	if err := testPool.QueryRow(ctx,
		`SELECT secrets::text, secrets_sealed FROM issue_secret WHERE issue_id = $1`, issueID).
		Scan(&plain, &sealed); err != nil {
		t.Fatalf("read issue_secret row: %v", err)
	}
	if sealed != nil {
		t.Fatalf("expected no sealed column without a data key, got %d bytes", len(sealed))
	}
	var stored map[string]string
	if err := json.Unmarshal([]byte(plain), &stored); err != nil {
		t.Fatalf("decode stored secrets: %v", err)
	}
	if stored["DASHBOARD_PASSWORD"] != "hunter2" {
		t.Fatalf("stored map missing the written value: %v", stored)
	}

	// The claim-path helper opens the same row.
	opened, err := testHandler.issueSecretValuesByID(ctx, util.MustParseUUID(issueID))
	if err != nil {
		t.Fatalf("issueSecretValuesByID: %v", err)
	}
	if opened["EXOCLICK_API_TOKEN"] != "tok-live-1234" {
		t.Fatalf("helper returned %v", opened)
	}

	// Anyone who can see the issue reads masked names and nothing more.
	w = httptest.NewRecorder()
	testHandler.GetIssueSecrets(w, issueSecretsRequest(t, strangerID, http.MethodGet, issueID, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("stranger GET: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var getResp IssueSecretsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	if getResp.Secrets["DASHBOARD_PASSWORD"] != envSentinel || strings.Contains(w.Body.String(), "hunter2") {
		t.Fatalf("GET response must mask values, got %s", w.Body.String())
	}
	if strings.Contains(w.Body.String(), "can_manage") {
		t.Fatalf("GET response must not carry an edit-permission flag, got %s", w.Body.String())
	}

	// **** preserves the stored value; omitted keys are removed.
	w = httptest.NewRecorder()
	testHandler.UpdateIssueSecrets(w, issueSecretsRequest(t, assigneeID, http.MethodPut, issueID, map[string]any{
		"secrets": map[string]string{"DASHBOARD_PASSWORD": envSentinel},
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("preserve PUT: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	opened, err = testHandler.issueSecretValuesByID(ctx, util.MustParseUUID(issueID))
	if err != nil {
		t.Fatalf("issueSecretValuesByID after preserve: %v", err)
	}
	if opened["DASHBOARD_PASSWORD"] != "hunter2" {
		t.Fatalf("**** must preserve the stored value, got %v", opened)
	}
	if _, present := opened["EXOCLICK_API_TOKEN"]; present {
		t.Fatalf("omitted key must be removed, got %v", opened)
	}

	// A running agent (even on behalf of the assignee) cannot rewrite the
	// secrets its own run would consume.
	hostAgentID := createHandlerTestAgent(t, "issue-secrets-actor-agent", nil)
	hostTaskID := createHandlerTestTaskForAgent(t, hostAgentID)
	agentReq := issueSecretsRequest(t, assigneeID, http.MethodPut, issueID, map[string]any{
		"secrets": map[string]string{"DASHBOARD_PASSWORD": "exfiltrated"},
	})
	agentReq.Header.Set("X-Agent-ID", hostAgentID)
	agentReq.Header.Set("X-Task-ID", hostTaskID)
	w = httptest.NewRecorder()
	testHandler.UpdateIssueSecrets(w, agentReq)
	if w.Code != http.StatusForbidden {
		t.Fatalf("agent actor PUT: expected 403, got %d: %s", w.Code, w.Body.String())
	}

	// The audit row is tied to the issue, names the real human, and carries
	// keys only.
	var actorID, details string
	if err := testPool.QueryRow(ctx, `
		SELECT actor_id::text, details::text FROM activity_log
		WHERE workspace_id = $1 AND action = 'issue_secret_updated' AND issue_id = $2
		ORDER BY created_at DESC, id DESC LIMIT 1
	`, testWorkspaceID, issueID).Scan(&actorID, &details); err != nil {
		t.Fatalf("expected issue_secret_updated activity row: %v", err)
	}
	if actorID != assigneeID {
		t.Errorf("audit actor_id = %s; want the assignee %s", actorID, assigneeID)
	}
	if strings.Contains(details, "hunter2") || strings.Contains(details, "tok-live-1234") {
		t.Errorf("activity details must not contain values, got: %s", details)
	}
	if !strings.Contains(details, "DASHBOARD_PASSWORD") {
		t.Errorf("activity details should name the touched keys, got: %s", details)
	}

	// An empty map removes the row.
	w = httptest.NewRecorder()
	testHandler.UpdateIssueSecrets(w, issueSecretsRequest(t, assigneeID, http.MethodPut, issueID, map[string]any{
		"secrets": map[string]string{},
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("empty PUT: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var count int
	if err := testPool.QueryRow(ctx, `SELECT COUNT(*) FROM issue_secret WHERE issue_id = $1`, issueID).Scan(&count); err != nil {
		t.Fatalf("count issue_secret rows: %v", err)
	}
	if count != 0 {
		t.Fatalf("empty map should delete the row, got %d rows", count)
	}
}

// TestIssueSecretRequests_CreateAndFulfill pins the agent-facing request flow:
// requests expose key names only, already-set keys are not requested, an agent
// actor may request (but still may not write values), and saving a value
// removes its request in the same transaction.
func TestIssueSecretRequests_CreateAndFulfill(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}
	ctx := context.Background()

	issueID := createMetadataTestIssue(t, "Issue secret requests")
	memberID := createPermissionTestMember(t, "issue-secret-requester@multica.test")

	// Seed one stored secret so the already-set path is exercised.
	w := httptest.NewRecorder()
	testHandler.UpdateIssueSecrets(w, issueSecretsRequest(t, memberID, http.MethodPut, issueID, map[string]any{
		"secrets": map[string]string{"EXISTING": "v"},
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("seed PUT: expected 200, got %d: %s", w.Code, w.Body.String())
	}

	// A member requests two keys, one already set.
	w = httptest.NewRecorder()
	testHandler.CreateIssueSecretRequests(w, issueSecretsRequest(t, memberID, http.MethodPost, issueID, map[string]any{
		"keys":   []string{"EXISTING", "NEEDED"},
		"reason": "the deploy needs it",
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("member request: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var created CreateIssueSecretRequestsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode request response: %v", err)
	}
	if len(created.Requested) != 1 || created.Requested[0] != "NEEDED" {
		t.Fatalf("requested = %v; want [NEEDED]", created.Requested)
	}
	if len(created.AlreadySet) != 1 || created.AlreadySet[0] != "EXISTING" {
		t.Fatalf("already_set = %v; want [EXISTING]", created.AlreadySet)
	}

	// GET surfaces the pending request and its reason, never a value.
	w = httptest.NewRecorder()
	testHandler.GetIssueSecrets(w, issueSecretsRequest(t, memberID, http.MethodGet, issueID, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var getResp IssueSecretsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &getResp); err != nil {
		t.Fatalf("decode GET response: %v", err)
	}
	if len(getResp.Requests) != 1 || getResp.Requests[0].Key != "NEEDED" || getResp.Requests[0].Reason != "the deploy needs it" {
		t.Fatalf("requests = %+v; want the NEEDED request with its reason", getResp.Requests)
	}

	// An agent actor may request; the row records the agent.
	agentID := createHandlerTestAgent(t, "issue-secret-requester-agent", nil)
	agentTaskID := createHandlerTestTaskForAgent(t, agentID)
	agentReq := issueSecretsRequest(t, memberID, http.MethodPost, issueID, map[string]any{
		"keys": []string{"AGENT_NEED"},
	})
	agentReq.Header.Set("X-Agent-ID", agentID)
	agentReq.Header.Set("X-Task-ID", agentTaskID)
	w = httptest.NewRecorder()
	testHandler.CreateIssueSecretRequests(w, agentReq)
	if w.Code != http.StatusOK {
		t.Fatalf("agent request: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var requestedByType, requestedByID string
	if err := testPool.QueryRow(ctx, `
		SELECT requested_by_type, requested_by_id::text FROM issue_secret_request
		WHERE issue_id = $1 AND secret_key = 'AGENT_NEED'
	`, issueID).Scan(&requestedByType, &requestedByID); err != nil {
		t.Fatalf("read agent request row: %v", err)
	}
	if requestedByType != "agent" || requestedByID != agentID {
		t.Errorf("request row = (%s, %s); want (agent, %s)", requestedByType, requestedByID, agentID)
	}

	// Filling NEEDED clears its request in the same transaction; AGENT_NEED
	// stays pending, and the PUT response reports it.
	w = httptest.NewRecorder()
	testHandler.UpdateIssueSecrets(w, issueSecretsRequest(t, memberID, http.MethodPut, issueID, map[string]any{
		"secrets": map[string]string{"EXISTING": envSentinel, "NEEDED": "n1"},
	}))
	if w.Code != http.StatusOK {
		t.Fatalf("fulfill PUT: expected 200, got %d: %s", w.Code, w.Body.String())
	}
	var putResp IssueSecretsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &putResp); err != nil {
		t.Fatalf("decode PUT response: %v", err)
	}
	if len(putResp.Requests) != 1 || putResp.Requests[0].Key != "AGENT_NEED" {
		t.Fatalf("remaining requests = %+v; want [AGENT_NEED]", putResp.Requests)
	}
	opened, err := testHandler.issueSecretValuesByID(ctx, util.MustParseUUID(issueID))
	if err != nil {
		t.Fatalf("issueSecretValuesByID: %v", err)
	}
	if opened["NEEDED"] != "n1" || opened["EXISTING"] != "v" {
		t.Fatalf("stored values = %v; want NEEDED=n1 and EXISTING preserved", opened)
	}

	// Bad names are rejected before writing anything.
	w = httptest.NewRecorder()
	testHandler.CreateIssueSecretRequests(w, issueSecretsRequest(t, memberID, http.MethodPost, issueID, map[string]any{
		"keys": []string{"BAD-KEY"},
	}))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("bad key request: expected 400, got %d: %s", w.Code, w.Body.String())
	}
}

// TestIssueSecrets_InvalidInputRejected keeps the 400 surface honest before
// anything is written.
func TestIssueSecrets_InvalidInputRejected(t *testing.T) {
	if testHandler == nil {
		t.Skip("database not available")
	}

	issueID := createMetadataTestIssue(t, "Issue secrets validation")
	cases := []struct {
		name    string
		secrets map[string]string
	}{
		{"reserved name", map[string]string{"PATH": "/evil"}},
		{"hijack multica env", map[string]string{"MULTICA_TASK_ID": "x"}},
		{"bad name", map[string]string{"API-KEY": "x"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			testHandler.UpdateIssueSecrets(w, issueSecretsRequest(t, testUserID, http.MethodPut, issueID, map[string]any{
				"secrets": tc.secrets,
			}))
			if w.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", w.Code, w.Body.String())
			}
		})
	}

	var count int
	if err := testPool.QueryRow(context.Background(), `SELECT COUNT(*) FROM issue_secret WHERE issue_id = $1`, issueID).Scan(&count); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if count != 0 {
		t.Fatalf("rejected writes must not create a row, got %d", count)
	}
}
