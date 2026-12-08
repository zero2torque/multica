package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/spf13/cobra"

	"github.com/multica-ai/multica/server/internal/cli"
)

// multica issue secret request — the agent-facing side of per-issue secrets.
// The command only names keys; the issue page renders a form from the pending
// requests and the values go straight into the secrets store from there, so a
// credential never passes through the agent's command line or transcript.

var issueSecretCmd = &cobra.Command{
	Use:   "secret",
	Short: "Secrets an issue needs from a human",
}

var issueSecretRequestCmd = &cobra.Command{
	Use:   "request <issue-id> <KEY> [KEY...] [--reason text]",
	Short: "Ask a human to fill secrets in on the issue page",
	Long: `Request secrets for an issue. The issue page renders a form listing each
pending key; any workspace member can fill the values there. Values never pass
through this command. Keys the issue already has are reported as already set
and are not requested again.`,
	Args: cobra.MinimumNArgs(2),
	RunE: runIssueSecretRequest,
}

func init() {
	issueSecretCmd.AddCommand(issueSecretRequestCmd)
	issueSecretRequestCmd.Flags().String("reason", "", "Why these secrets are needed (shown in the form)")
	issueSecretRequestCmd.Flags().String("output", "text", "Output format: text or json")
	issueCmd.AddCommand(issueSecretCmd)
}

func runIssueSecretRequest(cmd *cobra.Command, args []string) error {
	client, err := newAPIClient(cmd)
	if err != nil {
		return err
	}
	ctx, cancel := cli.APIContext(context.Background())
	defer cancel()

	issueRef, err := resolveIssueRef(ctx, client, args[0])
	if err != nil {
		return fmt.Errorf("resolve issue: %w", err)
	}

	body := map[string]any{"keys": args[1:]}
	if reason, _ := cmd.Flags().GetString("reason"); strings.TrimSpace(reason) != "" {
		body["reason"] = reason
	}

	var result struct {
		Requested  []string `json:"requested"`
		AlreadySet []string `json:"already_set"`
	}
	if err := client.PostJSON(ctx, "/api/issues/"+issueRef.ID+"/secret-requests", body, &result); err != nil {
		return err
	}

	if output, _ := cmd.Flags().GetString("output"); output == "json" {
		return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
	}

	out := cmd.OutOrStdout()
	if len(result.Requested) > 0 {
		fmt.Fprintf(out, "Requested: %s\n", strings.Join(result.Requested, ", "))
		fmt.Fprintln(out, "The issue page now shows a form for a workspace member to fill these in.")
	} else {
		fmt.Fprintln(out, "Nothing to request: every key already has a value on this issue.")
	}
	if len(result.AlreadySet) > 0 {
		fmt.Fprintf(out, "Already set: %s\n", strings.Join(result.AlreadySet, ", "))
	}
	return nil
}
