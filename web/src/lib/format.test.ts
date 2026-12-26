import { describe, expect, it } from "vitest";
import { formatDate, formatDateTime, formatRelativeTime, formatVideoTimestamp } from "./format";

describe("format helpers", () => {
  it("formats dates using Intl without throwing", () => {
    expect(formatDate("2026-05-10T14:30:00Z", "UTC")).toContain("2026");
    expect(formatDateTime("2026-05-10T14:30:00Z", "UTC")).toContain("2026");
  });

  it("formats relative times using Intl.RelativeTimeFormat", () => {
    const now = new Date("2026-05-10T12:00:00Z");
    expect(formatRelativeTime("2026-05-11T12:00:00Z", now)).toBe("tomorrow");
    expect(formatRelativeTime("2026-05-10T14:00:00Z", now)).toBe("in 2 hours");
    expect(formatRelativeTime("2026-05-10T11:45:00Z", now)).toBe("15 minutes ago");
  });

  it("formats video timestamps as m:ss.d (W-V5)", () => {
    expect(formatVideoTimestamp(0)).toBe("0:00.0");
    expect(formatVideoTimestamp(12400)).toBe("0:12.4");
    expect(formatVideoTimestamp(75000)).toBe("1:15.0");
    expect(formatVideoTimestamp(-500)).toBe("0:00.0");
  });
});
