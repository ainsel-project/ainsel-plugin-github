/** @vitest-environment jsdom */
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import { LivePage } from "./LivePage";
import { get, PluginTestProvider } from "./testing/sdk";
import type { Item, Repo, Run, Subject } from "./api";

// The console wraps every page in the plugin context; the mock answers for it
// and refuses to fill one without a provider, so every render goes through
// this helper.
function renderPage() {
  return render(
    <PluginTestProvider>
      <LivePage />
    </PluginTestProvider>,
  );
}

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

beforeEach(() => {
  get.mockReset();
  // A fetch left anywhere in the page would go past the console's api client —
  // with no credential of the caller's own — so it has to fail loudly here.
  vi.stubGlobal(
    "fetch",
    vi.fn(() => {
      throw new Error("the page must call the SDK api client, not fetch");
    }),
  );
});

const BASE = "https://github.com";
const REFRESH_MS = 30_000;

// A moment a fixed distance in the past, so relative labels and window maths
// can be asserted without racing the clock.
function ago(ms: number): string {
  return new Date(Date.now() - ms).toISOString();
}

function subject(
  repo: string,
  number: number,
  kind: string,
  title?: string,
): Subject {
  return { repo, number, kind, title };
}

function makeRun(id: string, overrides: Partial<Run> = {}): Run {
  return {
    id,
    agent: "github-developer-demo",
    role: "developer",
    status: "running",
    connector: "github",
    start: ago(10 * 60_000),
    costKnown: false,
    subject: subject("owner/apps", 10, "issue", "Add the widget"),
    url: `${BASE}/owner/apps/issues/10`,
    ...overrides,
  };
}

function makeItem(runs: Run[], overrides: Partial<Item> = {}): Item {
  return {
    subject: runs[0]?.subject ?? subject("owner/apps", 10, "issue"),
    url: runs[0]?.url ?? `${BASE}/owner/apps/issues/10`,
    runs,
    durationMs: runs.reduce((total, run) => total + (run.durationMs ?? 0), 0),
    costKnown: false,
    lastActivity: runs[0]?.start ?? ago(60_000),
    prs: [],
    ...overrides,
  };
}

function answers(runs: Run[], prs: Run[] = []): void {
  const items: Item[] = [];
  if (runs.length > 0) items.push(makeItem(runs));
  const repos: Repo[] =
    items.length > 0 || prs.length > 0
      ? [
          {
            repo: "owner/apps",
            url: `${BASE}/owner/apps`,
            items:
              prs.length > 0
                ? [...items, makeItem(prs, { prs: [] })]
                : items,
            costKnown: false,
          },
        ]
      : [];
  // One mock answers both reads the page makes — the plugin's /work and the
  // hub's /agents — split by path, the way the console binds the two clients.
  // With no names registered the page falls back to ids, which is what most
  // of these tests assert on.
  get.mockImplementation(async (path: string) =>
    path === "/agents" ? agentsBody : { repos },
  );
}

// What the hub's /agents answers by default: nothing, so every agent keeps its
// id. A test that wants names sets this before rendering.
let agentsBody: unknown = { items: [] };

beforeEach(() => {
  agentsBody = { items: [] };
});

async function rendered(): Promise<void> {
  await screen.findByText("Agent fleet");
}

// panelOf is the console's panel that carries this title. The page's panels are
// sections; the title is the only handle a reader has on them, so it is the
// handle these tests use too.
function panelOf(title: string): HTMLElement {
  return screen.getByText(title).closest("section") as HTMLElement;
}

// kpi reads one headline figure by its label: the number and the line under it.
// The label is matched against the card's own label, not the whole page: the
// spend total also sits under the role split, so a bare text search finds two.
function kpi(label: string): { value: string | null; sub: string | null } {
  const card = Array.from(document.querySelectorAll<HTMLElement>(".github-live-kpi")).find(
    (node) => node.querySelector(".github-live-kpi-label")?.textContent === label,
  );
  if (!card) throw new Error(`no headline figure labelled ${label}`);
  return {
    value: card.querySelector(".github-live-kpi-value")?.textContent ?? null,
    sub: card.querySelector(".github-live-kpi-sub")?.textContent ?? null,
  };
}

function workCalls(): number {
  return get.mock.calls.filter(([path]) => path === "/work").length;
}

describe("LivePage", () => {
  it("asks the work API for a one-day window", async () => {
    answers([]);
    renderPage();
    await rendered();
    expect(get).toHaveBeenCalledWith("/work", {
      query: expect.objectContaining({ since: "1d" }),
    });
  });

  it("shows the headline figures for the runs in the window", async () => {
    answers([
      makeRun("r-run", { status: "running" }),
      makeRun("r-queued", {
        status: "queued",
        agent: "github-refiner-demo",
        role: "refiner",
      }),
      makeRun("r-done", {
        status: "success",
        end: ago(5 * 60_000),
        durationMs: 90_000,
      }),
    ]);

    renderPage();
    await rendered();

    // Two agents hold active runs out of the two that ran at all.
    expect(kpi("Active agents")).toEqual({ value: "2 / 2", sub: "1 running · 1 waiting" });
    expect(kpi("Queued runs")).toEqual({ value: "1", sub: "Oldest waiting 10m" });
    expect(kpi("Runs · 24h")).toEqual({ value: "3", sub: "0 failed" });
    expect(kpi("Success rate")).toEqual({ value: "100%", sub: "Of 1 finished runs" });
    expect(kpi("Agent time · 24h")).toEqual({ value: "1m 30s", sub: "Median run 1m" });
  });

  it("draws a row per agent with its current work and its day", async () => {
    answers([
      makeRun("r-run", { status: "running" }),
      makeRun("r-done", {
        status: "success",
        end: ago(2 * 60 * 60_000),
        durationMs: 60_000,
      }),
      makeRun("r-other", {
        agent: "github-reviewer-demo",
        role: "reviewer",
        status: "success",
        end: ago(60_000),
        durationMs: 30_000,
      }),
    ]);

    renderPage();
    await rendered();

    const table = within(panelOf("Agent fleet")).getByTestId("register-table");
    const rows = within(table).getAllByRole("row");
    // Header plus one row per agent, most recent activity first.
    expect(rows).toHaveLength(3);
    expect(within(rows[1]).getByText("github-developer-demo")).toBeDefined();
    const link = within(rows[1]).getByRole("link", { name: "Issue #10 Add the widget" });
    // The thread opens in a new tab: the board stays put behind it.
    expect((link as HTMLAnchorElement).target).toBe("_blank");
    // The current work names the repository and how long the run has been going.
    expect(within(rows[1]).getByText("owner/apps · running 10m")).toBeDefined();
    expect(within(rows[1]).getByText("Running")).toBeDefined();
    expect(within(rows[2]).getByText("github-reviewer-demo")).toBeDefined();
    expect(within(rows[2]).getByText("Idle")).toBeDefined();
    // The dev agent's two runs add to 1m 00s; the reviewer's single run is 30s.
    expect(within(rows[1]).getByText("1m 00s")).toBeDefined();
    expect(within(rows[2]).getByText("30s")).toBeDefined();
  });

  it("shows the run queue's tabs with their runs", async () => {
    agentsBody = {
      items: [{ id: "github-developer-demo", displayName: "Wedge" }],
    };
    answers([
      makeRun("r-run", { status: "running" }),
      makeRun("r-queued", { status: "queued" }),
      makeRun("r-done", {
        status: "failure",
        end: ago(60_000),
        durationMs: 20_000,
      }),
    ]);

    renderPage();
    await rendered();

    const queue = panelOf("Run queue");
    // Running is the tab the board opens on.
    expect(within(queue).getByRole("tab", { name: "Running (1)" }).getAttribute("aria-selected")).toBe("true");
    let table = within(queue).getByTestId("register-table");
    expect(within(table).getByText("Wedge")).toBeDefined();
    expect(within(table).queryByText("github-developer-demo")).toBeNull();

    fireEvent.click(within(queue).getByRole("tab", { name: "Queued (1)" }));
    table = within(queue).getByTestId("register-table");
    // The link carries the thread's title; its number sits beside it, muted.
    expect(within(table).getByRole("link", { name: "Add the widget" })).toBeDefined();
    expect(within(table).getByText("Issue #10")).toBeDefined();

    fireEvent.click(within(queue).getByRole("tab", { name: "Recently finished (1)" }));
    table = within(queue).getByTestId("register-table");
    // The finished run's duration and its failure, under the Finished column.
    expect(within(table).getByText("20s")).toBeDefined();
    expect(within(table).getByText("Failed")).toBeDefined();
    expect(within(table).getByText("Finished")).toBeDefined();
  });

  it("lists only the newest six finished runs in the queue", async () => {
    const finished = Array.from({ length: 8 }, (_, index) =>
      makeRun(`r-${index}`, {
        status: "success",
        end: ago((index + 1) * 60_000),
        durationMs: 10_000,
        subject: subject("owner/apps", 100 + index, "issue", `Task ${index}`),
        url: `${BASE}/owner/apps/issues/${100 + index}`,
      }),
    );
    answers(finished);

    renderPage();
    await rendered();

    const queue = panelOf("Run queue");
    fireEvent.click(within(queue).getByRole("tab", { name: "Recently finished (6)" }));
    const table = within(queue).getByTestId("register-table");
    // Header plus six finished runs.
    expect(within(table).getAllByRole("row")).toHaveLength(7);
    expect(within(table).queryByText("Task 7")).toBeNull();
    expect(within(table).getByText("Task 0")).toBeDefined();
  });

  it("falls back to the agent id when the hub lists no name for it", async () => {
    agentsBody = { items: [{ id: "someone-else", displayName: "Other" }] };
    answers([makeRun("r-run", { status: "running" })]);

    renderPage();
    await rendered();

    const table = within(panelOf("Agent fleet")).getByTestId("register-table");
    const rows = within(table).getAllByRole("row");
    expect(within(rows[1]).getByText("github-developer-demo")).toBeDefined();
  });

  it("says so when the window holds nothing", async () => {
    answers([]);
    renderPage();
    await rendered();
    expect(
      screen.getByText("No agent activity in the last 24 hours"),
    ).toBeDefined();
    const queue = panelOf("Run queue");
    expect(within(queue).getByText("Nothing running.")).toBeDefined();
    fireEvent.click(within(queue).getByRole("tab", { name: "Queued (0)" }));
    expect(within(queue).getByText("Nothing queued.")).toBeDefined();
    fireEvent.click(within(queue).getByRole("tab", { name: "Recently finished (0)" }));
    expect(within(queue).getByText("Nothing finished yet.")).toBeDefined();
    expect(kpi("Success rate").value).toBe("—");
    expect(kpi("Queued runs").sub).toBe("Nothing waiting");
  });

  // The plugin only observes, so an empty board is often an empty list of
  // observed groups — the answer says so, and the page shows the answer with the
  // way to change it rather than a bare zero.
  it("shows the empty answer's reason with a link to Settings", async () => {
    const REASON = "no groups are observed yet — set the groups to observe in the plugin's Settings or over MCP";
    get.mockResolvedValue({ repos: [], reason: REASON });
    renderPage();
    await rendered();

    expect(await screen.findByText(REASON)).toBeDefined();
    const settings = screen.getByRole("link", { name: "Settings" });
    expect(settings.getAttribute("href")).toContain("settings");
    expect(screen.getByTestId("notice").getAttribute("data-variant")).toBe("info");
  });

  it("says nothing about groups when the answer carries no reason", async () => {
    answers([]);
    renderPage();
    await rendered();

    expect(screen.queryByRole("link", { name: "Settings" })).toBeNull();
    expect(screen.queryByTestId("notice")).toBeNull();
  });

  it("names the failure when the API cannot be reached", async () => {
    get.mockRejectedValue(new Error("boom"));
    renderPage();
    expect(await screen.findByText("Could not reach work API")).toBeDefined();
  });

  it("calls out a run that failed in the last hour, with a link to its thread", async () => {
    agentsBody = {
      items: [{ id: "github-developer-demo", displayName: "Wedge" }],
    };
    answers([
      makeRun("r-failed", {
        status: "failure",
        end: ago(10 * 60_000),
        durationMs: 60_000,
        subject: subject("owner/apps", 10, "issue", "Add the widget"),
      }),
    ]);

    renderPage();
    await rendered();

    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("1 run failed in the last hour.");
    expect(alert.textContent).toContain("Wedge stopped on");
    const link = within(alert).getByRole("link", { name: "Issue #10 Add the widget" });
    expect((link as HTMLAnchorElement).href).toBe(`${BASE}/owner/apps/issues/10`);
    expect(kpi("Runs · 24h").sub).toBe("1 failed");
  });

  it("says a timed-out run timed out, and counts the rest of the failures", async () => {
    answers([
      makeRun("r-timeout", {
        status: "timeout",
        end: ago(5 * 60_000),
        durationMs: 60_000,
      }),
      makeRun("r-failure", {
        status: "failure",
        end: ago(20 * 60_000),
        durationMs: 60_000,
      }),
    ]);

    renderPage();
    await rendered();

    const alert = screen.getByRole("alert");
    expect(alert.textContent).toContain("2 runs failed in the last hour.");
    expect(alert.textContent).toContain("timed out on");
    expect(alert.textContent).toContain("and 1 more.");
  });

  it("stays quiet about a failure that is more than an hour old", async () => {
    answers([
      makeRun("r-old", {
        status: "failure",
        end: ago(2 * 60 * 60_000),
        durationMs: 60_000,
      }),
    ]);

    renderPage();
    await rendered();

    expect(screen.queryByRole("alert")).toBeNull();
    expect(kpi("Success rate")).toEqual({ value: "0.0%", sub: "Of 1 finished runs" });
  });

  it("reports the success rate over finished runs only", async () => {
    answers([
      makeRun("r-running", { status: "running" }),
      makeRun("r-ok", { status: "success", end: ago(60_000), durationMs: 1_000 }),
      makeRun("r-bad", { status: "failure", end: ago(120_000), durationMs: 1_000 }),
    ]);

    renderPage();
    await rendered();

    // The running run is not finished, so it is not in the denominator.
    expect(kpi("Success rate")).toEqual({ value: "50.0%", sub: "Of 2 finished runs" });
  });

  it("sums the known spend and says how many runs it leaves out", async () => {
    answers([
      makeRun("r-a", { status: "success", end: ago(60_000), durationMs: 1_000, costKnown: true, costUsd: 0.5 }),
      makeRun("r-b", { status: "success", end: ago(90_000), durationMs: 1_000, costKnown: true, costUsd: 0.25 }),
      makeRun("r-c", { status: "success", end: ago(120_000), durationMs: 1_000, costKnown: false }),
    ]);

    renderPage();
    await rendered();

    expect(kpi("Spend · 24h")).toEqual({
      value: "$0.75",
      sub: "Excludes 1 unpriced run",
    });
  });

  it("draws the throughput stacked by role over the day", async () => {
    answers([
      makeRun("r-dev", {
        status: "success",
        start: ago(5 * 60_000),
        end: ago(4 * 60_000),
        durationMs: 60_000,
      }),
      makeRun("r-rev", {
        role: "reviewer",
        status: "success",
        start: ago(4 * 60_000),
        end: ago(3 * 60_000),
        durationMs: 60_000,
      }),
    ]);

    renderPage();
    await rendered();

    const throughput = panelOf("Throughput");
    expect(
      within(throughput).getByRole("img", {
        name: "Stacked bar chart of runs started per hour by role over the last 24 hours",
      }),
    ).toBeDefined();
    // Both runs started in the last hour, so the newest bar holds two.
    expect(within(throughput).getByTitle("0h ago: 2 runs")).toBeDefined();
    // The axis spells out the hours, and the legend names the roles in the bars.
    for (const tick of ["24h", "18h", "12h", "6h", "Now"]) {
      expect(within(throughput).getByText(tick)).toBeDefined();
    }
    expect(within(throughput).getByText("Developer")).toBeDefined();
    expect(within(throughput).getByText("Reviewer")).toBeDefined();
    expect(within(throughput).getByText(/Each bar is one hour/)).toBeDefined();
  });

  it("splits the finished time by role, with its share, and totals the spend", async () => {
    answers([
      makeRun("r-dev", { status: "success", end: ago(5 * 60_000), durationMs: 60_000 }),
      makeRun("r-rev", {
        role: "reviewer",
        status: "success",
        end: ago(4 * 60_000),
        durationMs: 60_000,
      }),
    ]);

    renderPage();
    await rendered();

    const split = panelOf("Agent time by role");
    expect(within(split).getByText("Developer")).toBeDefined();
    expect(within(split).getByText("Reviewer")).toBeDefined();
    // Each role took half of the finished time.
    expect(within(split).getAllByText("1m 00s · 50%")).toHaveLength(2);
    expect(within(split).getByText("Spend · 24h")).toBeDefined();
  });

  it("refreshes until paused, and fetches again at once on resume", async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    answers([makeRun("r-run", { status: "running" })]);

    renderPage();
    await rendered();
    const before = workCalls();

    fireEvent.click(screen.getByRole("button", { name: "Pause" }));
    expect(screen.getByText(/^Paused · updated/)).toBeDefined();
    await act(async () => {
      vi.advanceTimersByTime(REFRESH_MS * 2);
    });
    expect(workCalls()).toBe(before);

    fireEvent.click(screen.getByRole("button", { name: "Resume" }));
    expect(screen.getByText(/^Live · updated/)).toBeDefined();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(0);
    });
    expect(workCalls()).toBe(before + 1);

    await act(async () => {
      vi.advanceTimersByTime(REFRESH_MS);
    });
    expect(workCalls()).toBe(before + 2);
  });

  it("says how long ago the board last heard from the API", async () => {
    answers([makeRun("r-run", { status: "running" })]);

    renderPage();
    await rendered();

    expect(screen.getByText(/^Live · updated \d+s ago$/)).toBeDefined();
  });
});
