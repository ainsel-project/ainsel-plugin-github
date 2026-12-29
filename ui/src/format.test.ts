import { describe, expect, it } from "vitest";
import { formatCost, formatDuration, formatRelative, formatSince } from "./format";

describe("formatDuration", () => {
  it("says a run under a minute in seconds", () => {
    expect(formatDuration(42_000)).toBe("42s");
  });

  it("says a run under an hour in minutes and zero-padded seconds", () => {
    expect(formatDuration(185_000)).toBe("3m 05s");
  });

  it("says a longer run in hours and zero-padded minutes", () => {
    expect(formatDuration(3_720_000)).toBe("1h 02m");
  });

  it("says nothing for a run that recorded no time", () => {
    expect(formatDuration(0)).toBe("0s");
    expect(formatDuration(900)).toBe("0s");
  });
});

describe("formatCost", () => {
  it("prices a known cost to two decimals", () => {
    expect(formatCost(0.1234, true)).toBe("$0.12");
  });

  it("shows a dash when the cost is not known", () => {
    expect(formatCost(null, false)).toBe("—");
    expect(formatCost(0.1, false)).toBe("—");
    expect(formatCost(undefined, false)).toBe("—");
  });

  it("says $0.00 for a cost known to be zero", () => {
    expect(formatCost(0, true)).toBe("$0.00");
  });
});

describe("formatRelative", () => {
  const now = new Date("2024-06-02T12:00:00Z");

  function ago(offsetMs: number): string {
    return formatRelative(new Date(now.getTime() - offsetMs).toISOString(), now);
  }

  it("says just now for the last minute", () => {
    expect(ago(30_000)).toBe("just now");
  });

  it("counts minutes up to the hour", () => {
    expect(ago(5 * 60_000)).toBe("5 min ago");
    expect(ago(59 * 60_000)).toBe("59 min ago");
  });

  it("counts hours up to the day", () => {
    expect(ago(3 * 60 * 60_000)).toBe("3 h ago");
    expect(ago(23 * 60 * 60_000)).toBe("23 h ago");
  });

  it("counts days beyond that", () => {
    expect(ago(2 * 24 * 60 * 60_000)).toBe("2 d ago");
    expect(ago(30 * 24 * 60 * 60_000)).toBe("30 d ago");
  });

  it("says just now for something stamped in the future", () => {
    expect(ago(-10_000)).toBe("just now");
  });
});

describe("formatSince", () => {
  it("says a short span in seconds", () => {
    expect(formatSince(12_000)).toBe("12s");
  });

  it("says a span under an hour in whole minutes, without seconds", () => {
    expect(formatSince(3 * 60_000 + 40_000)).toBe("3m");
  });

  it("says a longer span in hours and zero-padded minutes", () => {
    expect(formatSince(3_900_000)).toBe("1h 05m");
  });

  it("never says a negative span", () => {
    expect(formatSince(-5_000)).toBe("0s");
  });
});
