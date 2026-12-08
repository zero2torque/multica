import { beforeEach, describe, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithI18n } from "../../test/i18n";

const apiMock = vi.hoisted(() => ({
  getIssueSecrets: vi.fn(),
  updateIssueSecrets: vi.fn(),
}));
vi.mock("@multica/core/api", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@multica/core/api")>()),
  api: apiMock,
}));
vi.mock("@multica/core/hooks", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@multica/core/hooks")>()),
  useWorkspaceId: () => "ws-1",
}));
const toastMock = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }));
vi.mock("sonner", () => ({ toast: toastMock }));

import { IssueSecretsSection } from "./issue-secrets-section";

function renderSection() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={queryClient}>
      <IssueSecretsSection issueId="issue-1" />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("IssueSecretsSection", () => {
  it("shows the editor on an issue without secrets", async () => {
    apiMock.getIssueSecrets.mockResolvedValue({ issue_id: "issue-1", secrets: {} });
    renderSection();
    expect(await screen.findByText("No secrets on this issue yet.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Manage secrets" })).toBeInTheDocument();
  });

  it("lists names masked and still offers the editor", async () => {
    apiMock.getIssueSecrets.mockResolvedValue({
      issue_id: "issue-1",
      secrets: { DASHBOARD_PASSWORD: "****", EXOCLICK_API_TOKEN: "****" },
    });
    renderSection();
    expect(await screen.findByRole("button", { name: /Secrets/ })).toBeInTheDocument();
    expect(screen.getAllByText("****")).toHaveLength(2);
    expect(screen.getByText("DASHBOARD_PASSWORD")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Manage secrets" })).toBeInTheDocument();
    expect(screen.getByText(/reach every agent run on this issue/)).toBeInTheDocument();
  });

  it("treats a payload without secrets as empty instead of crashing", async () => {
    apiMock.getIssueSecrets.mockResolvedValue({});
    renderSection();
    expect(await screen.findByText("No secrets on this issue yet.")).toBeInTheDocument();
  });

  it("adds a secret while preserving existing masked values", async () => {
    const user = userEvent.setup();
    apiMock.getIssueSecrets.mockResolvedValue({
      issue_id: "issue-1",
      secrets: { DASHBOARD_PASSWORD: "****" },
    });
    apiMock.updateIssueSecrets.mockResolvedValue({
      issue_id: "issue-1",
      secrets: { DASHBOARD_PASSWORD: "****", EXOCLICK_API_TOKEN: "****" },
    });
    renderSection();

    await user.click(await screen.findByRole("button", { name: "Manage secrets" }));
    await screen.findByRole("dialog");
    expect(screen.getByLabelText("Secret name")).toHaveValue("DASHBOARD_PASSWORD");
    expect(screen.getByLabelText("Secret value")).toHaveValue("****");

    await user.click(screen.getByRole("button", { name: "Add secret" }));
    const names = screen.getAllByLabelText("Secret name");
    const values = screen.getAllByLabelText("Secret value");
    await user.type(names[1]!, "EXOCLICK_API_TOKEN");
    await user.type(values[1]!, "tok-new");

    await user.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(apiMock.updateIssueSecrets).toHaveBeenCalledWith("issue-1", {
        secrets: { DASHBOARD_PASSWORD: "****", EXOCLICK_API_TOKEN: "tok-new" },
      }),
    );
    await waitFor(() => expect(toastMock.success).toHaveBeenCalledWith("Secrets saved"));
  });

  it("rejects duplicate names before calling the API", async () => {
    const user = userEvent.setup();
    apiMock.getIssueSecrets.mockResolvedValue({
      issue_id: "issue-1",
      secrets: { DASHBOARD_PASSWORD: "****" },
    });
    renderSection();

    await user.click(await screen.findByRole("button", { name: "Manage secrets" }));
    await screen.findByRole("dialog");
    await user.click(screen.getByRole("button", { name: "Add secret" }));
    const names = screen.getAllByLabelText("Secret name");
    await user.type(names[1]!, "DASHBOARD_PASSWORD");
    await user.click(screen.getByRole("button", { name: "Save" }));

    await waitFor(() =>
      expect(toastMock.error).toHaveBeenCalledWith("Secret names must be unique"),
    );
    expect(apiMock.updateIssueSecrets).not.toHaveBeenCalled();
  });
});
