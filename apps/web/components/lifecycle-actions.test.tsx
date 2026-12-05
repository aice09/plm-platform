import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { LifecycleActions } from "@/components/lifecycle-actions";
import { lifecycleAction, decideProposalAction, requestChangeAction } from "@/app/(app)/actions";

vi.mock("next/navigation", () => ({ useRouter: () => ({ refresh: vi.fn(), push: vi.fn() }) }));
vi.mock("@/app/(app)/actions", () => ({
  lifecycleAction: vi.fn(),
  decideProposalAction: vi.fn(),
  requestChangeAction: vi.fn(),
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const mocked = {
  lifecycle: vi.mocked(lifecycleAction),
  proposal: vi.mocked(decideProposalAction),
  change: vi.mocked(requestChangeAction),
};

beforeEach(() => {
  mocked.lifecycle.mockReset();
  mocked.proposal.mockReset();
  mocked.change.mockReset();
});
afterEach(cleanup);

describe("LifecycleActions", () => {
  it("offers only the allowed actions and explains the unavailable ones", () => {
    render(
      <LifecycleActions
        projectRef="p1"
        version={7}
        allowedActions={["hold", "cancel"]}
        unavailable={[{ action: "activate", label: "Activate", reason: "Not allowed while the project is active." }]}
      />,
    );
    expect(screen.getByRole("button", { name: "Put on hold" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "Cancel project" })).toBeEnabled();
    expect(screen.queryByRole("button", { name: "Activate" })).not.toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Why other actions are unavailable" })).toBeInTheDocument();
    expect(screen.getByText("Not allowed while the project is active.")).toBeInTheDocument();
  });

  it("requires a reason when the action needs one, then sends the action with the version", async () => {
    mocked.lifecycle.mockResolvedValue({ ok: true, data: {} as never });
    const user = userEvent.setup();
    render(<LifecycleActions projectRef="p1" version={7} allowedActions={["hold"]} unavailable={[]} />);

    await user.click(screen.getByRole("button", { name: "Put on hold" }));
    const dialog = screen.getByRole("dialog");
    await user.click(within(dialog).getByRole("button", { name: "Put on hold" }));

    expect(within(dialog).getByRole("alert")).toHaveTextContent("A reason is required for this action.");
    expect(mocked.lifecycle).not.toHaveBeenCalled();

    await user.type(within(dialog).getByLabelText(/Reason/), "Budget review");
    await user.click(within(dialog).getByRole("button", { name: "Put on hold" }));

    expect(mocked.lifecycle).toHaveBeenCalledWith("p1", 7, "hold", "Budget review");
  });

  it("shows the API message verbatim with the correlation id when the action is refused", async () => {
    const message = "separation of duties: the initiator cannot approve this request";
    mocked.proposal.mockResolvedValue({ ok: false, error: { code: "forbidden", message, correlationId: "corr-9" } });
    const user = userEvent.setup();
    render(<LifecycleActions projectRef="p1" version={3} allowedActions={["approve"]} unavailable={[]} />);

    await user.click(screen.getByRole("button", { name: "Approve proposal" }));
    await user.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Approve proposal" }));

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent(message);
    expect(alert).toHaveTextContent("corr-9");
    expect(mocked.proposal).toHaveBeenCalledWith("p1", 3, "approve", undefined);
  });

  it("routes governed actions through a change request instead of the lifecycle endpoint", async () => {
    mocked.change.mockResolvedValue({ ok: true, data: {} as never });
    const user = userEvent.setup();
    render(<LifecycleActions projectRef="p1" version={3} allowedActions={["close"]} unavailable={[]} />);

    await user.click(screen.getByRole("button", { name: "Request: Close" }));
    const dialog = screen.getByRole("dialog");
    await user.type(within(dialog).getByLabelText(/Reason/), "Delivered");
    await user.click(within(dialog).getByRole("button", { name: "Submit request" }));

    expect(mocked.change).toHaveBeenCalledWith("p1", "project.close", {}, "Delivered");
    expect(mocked.lifecycle).not.toHaveBeenCalled();
  });

  it("explains which blocking items refuse a close request, in the card and the close dialog", async () => {
    const user = userEvent.setup();
    const failing = [
      { key: "resources" as const, source: "rms", blocking: true, status: "fail" as const, reason: "2 allocated resources" },
    ];
    render(
      <LifecycleActions
        projectRef="p1"
        version={3}
        allowedActions={["close"]}
        unavailable={[]}
        closure={{ closable: false, failing }}
      />,
    );

    expect(screen.getByRole("heading", { name: "Why a close request is refused" })).toBeInTheDocument();
    expect(screen.getByText("2 allocated resources")).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Request: Close" }));
    expect(screen.getByRole("dialog")).toHaveTextContent("Refused for now: Resources.");
  });

  it("shows no refusal section when the checklist passes or close is not allowed", () => {
    const { unmount } = render(
      <LifecycleActions projectRef="p1" version={3} allowedActions={["close"]} unavailable={[]} closure={{ closable: true, failing: [] }} />,
    );
    expect(screen.queryByRole("heading", { name: "Why a close request is refused" })).not.toBeInTheDocument();
    unmount();

    render(
      <LifecycleActions
        projectRef="p1"
        version={3}
        allowedActions={["hold"]}
        unavailable={[]}
        closure={{ closable: false, failing: [{ key: "resources", source: "rms", blocking: true, status: "fail", reason: "x" }] }}
      />,
    );
    expect(screen.queryByRole("heading", { name: "Why a close request is refused" })).not.toBeInTheDocument();
  });
});
