package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/spf13/cobra"
)

func TestRunIssueSecretRequest(t *testing.T) {
	var body struct {
		Keys   []string `json:"keys"`
		Reason string   `json:"reason"`
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/issues/"+testIssueUUID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         testIssueUUID,
				"identifier": "MUL-1",
				"title":      "test issue",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/api/issues/"+testIssueUUID+"/secret-requests":
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request body: %v", err)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issue_id":    testIssueUUID,
				"requested":   []string{"TOKEN_B"},
				"already_set": []string{"TOKEN_A"},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	t.Setenv("MULTICA_SERVER_URL", server.URL)
	t.Setenv("MULTICA_WORKSPACE_ID", "ws-1")
	t.Setenv("MULTICA_TOKEN", "test-token")

	cmd := &cobra.Command{Use: "request"}
	cmd.Flags().String("reason", "", "")
	cmd.Flags().String("output", "text", "")
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)

	if err := runIssueSecretRequest(cmd, []string{testIssueUUID, "TOKEN_A", "TOKEN_B"}); err != nil {
		t.Fatalf("runIssueSecretRequest: %v", err)
	}
	if len(body.Keys) != 2 || body.Keys[0] != "TOKEN_A" || body.Keys[1] != "TOKEN_B" {
		t.Errorf("request keys = %v; want [TOKEN_A TOKEN_B]", body.Keys)
	}
	text := out.String()
	if !bytes.Contains([]byte(text), []byte("Requested: TOKEN_B")) {
		t.Errorf("output missing requested keys: %q", text)
	}
	if !bytes.Contains([]byte(text), []byte("Already set: TOKEN_A")) {
		t.Errorf("output missing already-set keys: %q", text)
	}
}
