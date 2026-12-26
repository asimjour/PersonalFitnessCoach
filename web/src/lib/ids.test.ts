import { describe, expect, it } from "vitest";
import { newClientId } from "./ids";

const UUID_V4_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;

describe("newClientId (W-M2)", () => {
  it("generates distinct UUID v4 values", () => {
    const a = newClientId();
    const b = newClientId();
    expect(a).toMatch(UUID_V4_RE);
    expect(b).toMatch(UUID_V4_RE);
    expect(a).not.toBe(b);
  });
});
