import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { UserPicker } from "@/components/user-picker";
import { searchDirectoryAction } from "@/app/(app)/actions";

// SEC-18: the API needs three characters for a directory search, so the picker asks for three before it searches.
vi.mock("@/app/(app)/actions", () => ({ searchDirectoryAction: vi.fn() }));
vi.mock("@/lib/ui/feedback", () => ({ notifyFailure: vi.fn() }));

const search = vi.mocked(searchDirectoryAction);

beforeEach(() => {
  search.mockReset();
  search.mockResolvedValue({ ok: true, data: [] });
});

afterEach(() => cleanup());

describe("UserPicker search length", () => {
  it("does not search for two characters and says why", async () => {
    render(<UserPicker name="user_id" label="Person" />);
    await userEvent.type(screen.getByRole("searchbox"), "al{enter}");

    expect(search).not.toHaveBeenCalled();
    expect(screen.getByRole("alert")).toHaveTextContent("at least 3 characters");
  });

  it("searches once there are three characters", async () => {
    render(<UserPicker name="user_id" label="Person" />);
    await userEvent.type(screen.getByRole("searchbox"), "ali{enter}");

    expect(search).toHaveBeenCalledWith("ali");
  });
});
