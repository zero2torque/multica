"use client";

import { useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Eye, EyeOff, KeyRound, Loader2, Plus, Trash2 } from "@multica/ui/icons";
import { toast } from "sonner";
import { api } from "@multica/core/api";
import { useWorkspaceId } from "@multica/core/hooks";
import { issueSecretsOptions } from "@multica/core/issues";
import { Button } from "@multica/ui/components/ui/button";
import { IconButton } from "@multica/ui/components/common/icon-button";
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle, DialogTrigger } from "@multica/ui/components/ui/dialog";
import { Input } from "@multica/ui/components/ui/input";
import { useT } from "../../i18n";
import { IssueSidebarCollapsible, IssueSidebarSectionHeader } from "./issue-sidebar-section";

// Per-issue secrets: a human enters them on the issue and every agent run on
// it receives them as env vars. The API never returns a value — the list
// shows names only and the editor round-trips "****" to keep stored values —
// so nothing here can leak a secret through the UI or a screenshot. Every
// member who can see the issue may edit the map.

const MASK = "****";

interface SecretRow {
  id: number;
  key: string;
  value: string;
  /** Existing rows start masked; new rows start empty. */
  existing: boolean;
  visible: boolean;
}

let nextRowId = 0;

function rowsFromKeys(keys: string[]): SecretRow[] {
  const rows = keys.map((key) => ({ id: nextRowId++, key, value: MASK, existing: true, visible: false }));
  return rows.length > 0 ? rows : [{ id: nextRowId++, key: "", value: "", existing: false, visible: true }];
}

export function IssueSecretsSection({ issueId }: { issueId: string }) {
  const { t } = useT("issues");
  const wsId = useWorkspaceId();
  const { data } = useQuery(issueSecretsOptions(wsId, issueId));
  const [open, setOpen] = useState(true);

  if (!data) return null;
  // Tolerate a payload without the expected shape (proxies, older servers):
  // a section must never take down the whole issue detail.
  const keys = Object.keys(data.secrets ?? {}).sort();

  return (
    <section>
      <IssueSidebarSectionHeader
        title={t(($) => $.detail.section_secrets)}
        count={keys.length}
        open={open}
        onOpenChange={setOpen}
        actions={<SecretEditorDialog issueId={issueId} keys={keys} />}
      />
      <IssueSidebarCollapsible open={open}>
        <div className="px-2">
          {keys.length === 0 ? (
            <p className="px-2 py-1.5 text-caption text-muted-foreground">
              {t(($) => $.detail.secrets.empty_editable)}
            </p>
          ) : (
            <ul>
              {keys.map((key) => (
                <li key={key} className="flex min-w-0 items-center justify-between gap-2 rounded-md px-2 py-1.5">
                  <span className="truncate font-mono text-caption [overflow-wrap:anywhere]">{key}</span>
                  <span className="shrink-0 font-mono text-micro text-faint-foreground" aria-hidden="true">{MASK}</span>
                </li>
              ))}
            </ul>
          )}
          <p className="px-2 pb-1.5 pt-1 text-caption text-muted-foreground">
            {t(($) => $.detail.secrets.description)}
          </p>
        </div>
      </IssueSidebarCollapsible>
    </section>
  );
}

function SecretEditorDialog({ issueId, keys }: { issueId: string; keys: string[] }) {
  const { t } = useT("issues");
  const wsId = useWorkspaceId();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const [rows, setRows] = useState<SecretRow[]>(() => rowsFromKeys(keys));
  const [saving, setSaving] = useState(false);

  const handleOpenChange = (next: boolean) => {
    if (next) setRows(rowsFromKeys(keys));
    setOpen(next);
  };

  const updateRow = (index: number, field: "key" | "value", val: string) => {
    setRows((prev) => prev.map((row, i) => (i === index ? { ...row, [field]: val } : row)));
  };

  const removeRow = (index: number) => {
    setRows((prev) => {
      const next = prev.filter((_, i) => i !== index);
      return next.length > 0 ? next : rowsFromKeys([]);
    });
  };

  const addRow = () => {
    setRows((prev) => [...prev, { id: nextRowId++, key: "", value: "", existing: false, visible: true }]);
  };

  const toggleVisibility = (index: number) => {
    setRows((prev) => prev.map((row, i) => (i === index ? { ...row, visible: !row.visible } : row)));
  };

  const handleSave = async () => {
    const payload: Record<string, string> = {};
    for (const row of rows) {
      const key = row.key.trim();
      if (!key) continue;
      if (Object.hasOwn(payload, key)) {
        toast.error(t(($) => $.detail.secrets.duplicate_keys_toast));
        return;
      }
      payload[key] = row.value;
    }

    setSaving(true);
    try {
      const resp = await api.updateIssueSecrets(issueId, { secrets: payload });
      queryClient.setQueryData(issueSecretsOptions(wsId, issueId).queryKey, resp);
      toast.success(t(($) => $.detail.secrets.saved_toast));
      setOpen(false);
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
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger
        render={
          <IconButton size="icon-xs" label={t(($) => $.detail.secrets.edit)}>
            <KeyRound />
          </IconButton>
        }
      />
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>{t(($) => $.detail.section_secrets)}</DialogTitle>
          <DialogDescription>{t(($) => $.detail.secrets.description)}</DialogDescription>
        </DialogHeader>
        <div className="flex flex-col gap-2">
          {rows.map((row, index) => (
            <div key={row.id} className="flex items-center gap-2">
              <Input
                value={row.key}
                onChange={(e) => updateRow(index, "key", e.target.value)}
                placeholder={t(($) => $.detail.secrets.name_placeholder)}
                aria-label={t(($) => $.detail.secrets.key_aria)}
                spellCheck={false}
                autoComplete="off"
                className="w-[42%] font-mono text-caption"
              />
              <div className="relative flex-1">
                <Input
                  type={row.visible ? "text" : "password"}
                  value={row.value}
                  onChange={(e) => updateRow(index, "value", e.target.value)}
                  placeholder={row.existing ? t(($) => $.detail.secrets.preserved_hint) : t(($) => $.detail.secrets.value_placeholder)}
                  aria-label={t(($) => $.detail.secrets.value_aria)}
                  spellCheck={false}
                  autoComplete="new-password"
                  className="pr-8 font-mono text-caption"
                />
                <button
                  type="button"
                  onClick={() => toggleVisibility(index)}
                  className="absolute right-2 top-1/2 -translate-y-1/2 text-muted-foreground hover:text-foreground"
                  aria-label={row.visible ? t(($) => $.detail.secrets.hide_value_aria) : t(($) => $.detail.secrets.show_value_aria)}
                >
                  {row.visible ? <EyeOff className="h-3.5 w-3.5" /> : <Eye className="h-3.5 w-3.5" />}
                </button>
              </div>
              <IconButton
                variant="ghost"
                size="icon-sm"
                onClick={() => removeRow(index)}
                className="text-muted-foreground hover:text-destructive"
                label={t(($) => $.detail.secrets.remove_aria)}
              >
                <Trash2 className="h-3.5 w-3.5" />
              </IconButton>
            </div>
          ))}
          <Button type="button" variant="outline" size="sm" onClick={addRow} className="self-start">
            <Plus className="h-3 w-3" />
            {t(($) => $.detail.secrets.add_action)}
          </Button>
        </div>
        <div className="flex items-center justify-end gap-2">
          <Button type="button" variant="outline" size="sm" onClick={() => setOpen(false)} disabled={saving}>
            {t(($) => $.detail.secrets.cancel)}
          </Button>
          <Button type="button" size="sm" onClick={() => void handleSave()} disabled={saving}>
            {saving && <Loader2 className="h-3.5 w-3.5 animate-spin" />}
            {t(($) => $.detail.secrets.save)}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  );
}
