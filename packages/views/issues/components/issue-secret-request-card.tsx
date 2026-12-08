"use client";

import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { KeyRound, Loader2 } from "@multica/ui/icons";
import { toast } from "sonner";
import { api } from "@multica/core/api";
import { useWorkspaceId } from "@multica/core/hooks";
import { issueSecretsOptions } from "@multica/core/issues";
import { Button } from "@multica/ui/components/ui/button";
import { Input } from "@multica/ui/components/ui/input";
import { useT } from "../../i18n";

// An agent asks for secrets with `multica issue secret request`; the pending
// requests render here as an inline form. Values go straight into the same
// write-only store as the sidebar editor, and satisfying a request removes it
// on save. The form never shows a stored value.

export function IssueSecretRequestCard({ issueId }: { issueId: string }) {
  const { t } = useT("issues");
  const wsId = useWorkspaceId();
  const queryClient = useQueryClient();
  const { data } = useQuery(issueSecretsOptions(wsId, issueId));
  const [values, setValues] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);

  const requests = data?.requests ?? [];
  if (!data || requests.length === 0) return null;

  const filled = requests.filter((request) => (values[request.key] ?? "").trim() !== "");

  const handleSave = async () => {
    if (filled.length === 0) return;
    // Round-trip the masked map so keys left blank keep their stored values;
    // blank request fields are omitted entirely, so their requests stay.
    const payload: Record<string, string> = { ...data.secrets };
    for (const request of filled) payload[request.key] = values[request.key] ?? "";
    setSaving(true);
    try {
      const resp = await api.updateIssueSecrets(issueId, { secrets: payload });
      queryClient.setQueryData(issueSecretsOptions(wsId, issueId).queryKey, resp);
      setValues({});
      toast.success(t(($) => $.detail.secret_requests.saved_toast));
    } catch (err) {
      toast.error(
        err instanceof Error && err.message
          ? err.message
          : t(($) => $.detail.secrets.save_failed_toast),
      );
    } finally {
      setSaving(false);
    }
  };

  return (
    <section className="mt-5 rounded-lg border bg-muted/40 p-3">
      <div className="flex items-center gap-2 text-body font-medium">
        <KeyRound className="h-4 w-4 shrink-0 text-muted-foreground" />
        {t(($) => $.detail.secret_requests.title)}
      </div>
      <p className="mt-1 text-caption text-muted-foreground">
        {t(($) => $.detail.secret_requests.description)}
      </p>
      <div className="mt-3 flex flex-col gap-3">
        {requests.map((request) => (
          <div key={request.key} className="flex flex-col gap-1">
            <span className="font-mono text-caption [overflow-wrap:anywhere]">{request.key}</span>
            {request.reason && (
              <span className="text-caption text-muted-foreground [overflow-wrap:anywhere]">{request.reason}</span>
            )}
            <Input
              type="password"
              value={values[request.key] ?? ""}
              onChange={(event) =>
                setValues((prev) => ({ ...prev, [request.key]: event.target.value }))
              }
              placeholder={t(($) => $.detail.secrets.value_placeholder)}
              aria-label={request.key}
              spellCheck={false}
              autoComplete="new-password"
              className="font-mono text-caption"
            />
          </div>
        ))}
      </div>
      <div className="mt-3 flex flex-wrap items-center justify-between gap-2">
        <span className="text-micro text-muted-foreground">
          {t(($) => $.detail.secret_requests.blank_hint)}
        </span>
        <Button
          type="button"
          size="sm"
          onClick={() => void handleSave()}
          disabled={saving || filled.length === 0}
        >
          {saving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
          {t(($) => $.detail.secret_requests.save)}
        </Button>
      </div>
    </section>
  );
}
