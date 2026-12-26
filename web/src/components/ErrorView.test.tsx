import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { mapApiError } from "../api/client";
import { ErrorView } from "./ErrorView";

describe("ErrorView (W-ER1)", () => {
  it("shows Reload button for 409 conflicts", async () => {
    const user = userEvent.setup();
    const onReload = vi.fn();
    const err = mapApiError(409, {
      error: { code: "conflict", message: "Version mismatch", request_id: "r-409" },
    });

    render(<ErrorView error={err} onReload={onReload} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Version mismatch");
    await user.click(screen.getByRole("button", { name: "Reload" }));
    expect(onReload).toHaveBeenCalledTimes(1);
  });

  it("shows request id and Try again button for 500 errors", async () => {
    const user = userEvent.setup();
    const onRetry = vi.fn();
    const err = mapApiError(500, {
      error: { code: "internal", message: "boom", request_id: "req-xyz" },
    });

    render(<ErrorView error={err} onRetry={onRetry} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Request ID: req-xyz");
    await user.click(screen.getByRole("button", { name: "Try again" }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });
});
