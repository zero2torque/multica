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

import { IssueSecretRequestCard } from "./issue-secret-request-card";

function renderCard() {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return renderWithI18n(
    <QueryClientProvider client={queryClient}>
      <IssueSecretRequestCard issueId="issue-1" />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  vi.clearAllMocks();
});

describe("IssueSecretRequestCard", () => {
  it("renders nothing without pending requests", async () => {
    apiMock.getIssueSecrets.mockResolvedValue({ issue_id: "issue-1", secrets: {}, requests: [] });
    const { container } = renderCard();
    await waitFor(() => expect(apiMock.getIssueSecrets).toHaveBeenCalledWith("issue-1"));
    await waitFor(() => expect(container).toBeEmptyDOMElement());
  });

  it("renders a password field and the reason for each request", async () => {
    apiMock.getIssueSecrets.mockResolvedValue({
      issue_id: "issue-1",
      secrets: {},
      requests: [
        { key: "EXOCLICK_API_TOKEN", reason: "the deploy needs it" },
        { key: "DASHBOARD_PASSWORD" },
      ],
    });
    renderCard();
    expect(await screen.findByText("Secrets needed to continue")).toBeInTheDocument();
    expect(screen.getByText("EXOCLICK_API_TOKEN")).toBeInTheDocument();
    expect(screen.getByText("the deploy needs it")).toBeInTheDocument();
    expect(screen.getByLabelText("EXOCLICK_API_TOKEN")).toHaveAttribute("type", "password");
    expect(screen.getByLabelText("DASHBOARD_PASSWORD")).toBeInTheDocument();
  });

  it("saves entered values while preserving masked keys and clearing the form", async () => {
    const user = userEvent.setup();
    apiMock.getIssueSecrets.mockResolvedValue({
      issue_id: "issue-1",
      secrets: { EXISTING: "****" },
      requests: [{ key: "DASHBOARD_PASSWORD" }],
    });
    apiMock.updateIssueSecrets.mockResolvedValue({
      issue_id: "issue-1",
      secrets: { EXISTING: "****", DASHBOARD_PASSWORD: "****" },
      requests: [],
    });
    renderCard();

    await user.type(await screen.findByLabelText("DASHBOARD_PASSWORD"), "hunter2");
    await user.click(screen.getByRole("button", { name: "Save secrets" }));

    await waitFor(() =>
      expect(apiMock.updateIssueSecrets).toHaveBeenCalledWith("issue-1", {
        secrets: { EXISTING: "****", DASHBOARD_PASSWORD: "hunter2" },
      }),
    );
    await waitFor(() => expect(toastMock.success).toHaveBeenCalledWith("Secrets saved"));
    await waitFor(() => expect(screen.queryByText("Secrets needed to continue")).not.toBeInTheDocument());
  });

  it("omits blank fields so their requests stay pending", async () => {
    const user = userEvent.setup();
    apiMock.getIssueSecrets.mockResolvedValue({
      issue_id: "issue-1",
      secrets: {},
      requests: [{ key: "TOKEN_A" }, { key: "TOKEN_B" }],
    });
    apiMock.updateIssueSecrets.mockResolvedValue({
      issue_id: "issue-1",
      secrets: { TOKEN_A: "****" },
      requests: [{ key: "TOKEN_B" }],
    });
    renderCard();

    await user.type(await screen.findByLabelText("TOKEN_A"), "a-value");
    await user.click(screen.getByRole("button", { name: "Save secrets" }));

    await waitFor(() =>
      expect(apiMock.updateIssueSecrets).toHaveBeenCalledWith("issue-1", {
        secrets: { TOKEN_A: "a-value" },
      }),
    );
    expect(await screen.findByLabelText("TOKEN_B")).toBeInTheDocument();
    expect(screen.queryByLabelText("TOKEN_A")).not.toBeInTheDocument();
  });
});
