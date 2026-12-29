// The rules the Issues & PRs page reads its threads by: which runs are still going,
// which one a thread is doing right now, how far its hand-off got, which view it
// belongs to, and what its totals add up to. They are pure functions over the /work
// payload, so the page's table, its tabs, its summary strip and its CSV export can
// never disagree about what a thread is.
import type { Item, Run } from "./api";
import { formatDuration } from "./format";

// A row is one thread: an issue with the pull requests nested under it, or a pull
// request that references no issue. The repo URL is carried beside the item because
// the item does not carry its repository's address.
export interface Row {
  item: Item;
  repoUrl: string;
}

// The roles in the order an agent hand-off happens. The hand-off segments read left to
// right in this order; any other role sorts after them, alphabetically.
export const ROLE_ORDER = ["refiner", "developer", "reviewer"];

// The verbs the hand-off segments are named by. An unknown role has no verb, so it is
// never a segment: it still shows in the run history and the Role filter.
const STAGE_VERB: Record<string, string> = {
  refiner: "Refine",
  developer: "Develop",
  reviewer: "Review",
};

// The view tabs. "all" is every thread; the other three are the questions an operator
// asks of the list (what is moving, what broke, what finished).
export type View = "all" | "progress" | "attention" | "done";

// The state a run, or a hand-off segment, is in. "pending" is a role that has no run
// on the thread yet.
export type Stage = "done" | "active" | "queued" | "failed" | "pending";

// The tone a status pill is drawn in. It is a colour family, not a stage: a timed-out
// run and a failed one are both "failed" in tone, but read differently in words.
export type Tone = "active" | "queued" | "failed" | "done" | "idle";

// threadKey names a thread on the page. An issue and a pull request share one number
// space per repository, so repo + number is enough to tell every thread apart.
export function threadKey(subject: Item["subject"]): string {
  return `${subject.repo}#${subject.number}`;
}

// The statuses that mean a run has not finished: the hub's queued and running, the
// same pair internal/work keeps as active.
export function isActive(run: Run): boolean {
  return run.status === "queued" || run.status === "running";
}

// The hub's two failure statuses. internal/work lists the invocation statuses as
// queued, running, success, failure and timeout, so a timed-out run is a failure the
// admin needs to see just as much as a failed one.
export function isFailed(run: Run): boolean {
  return run.status === "failure" || run.status === "timeout";
}

// An item's own runs and its linked pull requests' runs: the work done on the thread.
// The thread's run count, its status and the numbers its row adds up all read these —
// threadTotals adds up exactly this set, each run once.
export function allRuns(item: Item): Run[] {
  const runs = [...item.runs];
  for (const pr of item.prs) runs.push(...pr.runs);
  return runs;
}

// A whole thread added up: the item's own numbers plus each pull request nested under it,
// with every run counted once.
export interface ThreadTotals {
  runs: number;
  durationMs: number;
  // The thread's cost, or null when there is nothing to price: some run on the thread was
  // never priced, or no run ran at all.
  costUsd: number | null;
  // The strip's rule — false when a run the hub could not price is somewhere on the thread.
  // A thread with no runs is not unknown; it is empty.
  costKnown: boolean;
}

// threadTotals adds up a thread with the rule the summary strip has always used: an item's
// own numbers, then each nested pull request's own, never a pull request folded into its
// issue a second time. An item with no runs contributes nothing — it has no cost to know,
// and it does not make the sum unknown. The table's Agent time and Cost columns, the CSV
// export, the detail panel's cards and the strip all read it, so a row's cost and the
// strip's spend are the same money added two ways (docs/work-view.md).
export function threadTotals(item: Item): ThreadTotals {
  let runs = 0;
  let durationMs = 0;
  let costUsd = 0;
  let costKnown = true;
  let priced = false;
  const add = (member: Item) => {
    runs += member.runs.length;
    durationMs += member.durationMs;
    if (member.runs.length === 0) return;
    priced = true;
    if (member.costKnown && member.costUsd != null) costUsd += member.costUsd;
    else costKnown = false;
  };
  add(item);
  for (const pr of item.prs) add(pr);
  return { runs, durationMs, costUsd: priced && costKnown ? costUsd : null, costKnown };
}

// The run that started last: its status is what the thread is doing right now, where an
// older run's would report work that has since moved on.
export function newestRun(runs: Run[]): Run | null {
  let newest: Run | null = null;
  for (const run of runs) {
    if (
      newest === null ||
      new Date(run.start).getTime() > new Date(newest.start).getTime()
    ) {
      newest = run;
    }
  }
  return newest;
}

// stageOf says where a run stands. The hub's statuses are the five above; anything else
// the hub adds later is treated as not finished, because a run that is not known to be
// over must not read as done.
export function stageOf(run: Run | null): Stage {
  if (run === null) return "pending";
  if (run.status === "success") return "done";
  if (run.status === "queued") return "queued";
  if (isFailed(run)) return "failed";
  return "active";
}

// statusOf names the thread's status pill from its newest run. "Succeeded" rather than
// "Done" here: the Done view is a thread-level question, and a pill that says Done over
// a run that is still queued would contradict the view it sits in.
export function statusOf(run: Run | null): { label: string; tone: Tone } {
  if (run === null) return { label: "No runs", tone: "idle" };
  switch (stageOf(run)) {
    case "done":
      return { label: "Succeeded", tone: "done" };
    case "queued":
      return { label: "Queued", tone: "queued" };
    case "failed":
      return { label: run.status === "timeout" ? "Timed out" : "Failed", tone: "failed" };
    default:
      return { label: "Running", tone: "active" };
  }
}

// One hand-off segment: a role, its verb, and the state of that role's newest run on the
// thread. A thread with a second developer run reads the second one, which is the one
// the work is in now.
export interface Hand {
  role: string;
  name: string;
  stage: Stage;
}

export function handoff(item: Item): Hand[] {
  const runs = allRuns(item);
  return ROLE_ORDER.map((role) => ({
    role,
    name: STAGE_VERB[role],
    stage: stageOf(newestRun(runs.filter((run) => run.role === role))),
  }));
}

// handoffLabel names the furthest role that has a run and where it stands, so the
// column reads as "Review · in progress" rather than as three coloured bars.
export function handoffLabel(hand: Hand[]): string {
  let furthest: Hand | null = null;
  for (const segment of hand) {
    if (segment.stage !== "pending") furthest = segment;
  }
  if (furthest === null) return "Not started";
  return `${furthest.name} · ${STAGE_WORD[furthest.stage]}`;
}

// The words a stage reads as in a sentence: "Review · in progress", "Refine done".
export const STAGE_WORD: Record<Stage, string> = {
  done: "done",
  active: "in progress",
  queued: "queued",
  failed: "failed",
  pending: "not started",
};

// A thread is in progress while any of its runs has not finished, even when its newest
// run has: an older developer run still queued is work the thread is waiting on.
export function inProgress(item: Item): boolean {
  return allRuns(item).some(isActive);
}

// A thread needs attention when its newest run failed. An older failure that a later run
// has since superseded is not what the thread is doing now.
export function needsAttention(item: Item): boolean {
  const newest = newestRun(allRuns(item));
  return newest !== null && isFailed(newest);
}

// A thread is done when its newest run succeeded and nothing on it is still going.
export function isDone(item: Item): boolean {
  const newest = newestRun(allRuns(item));
  return newest !== null && newest.status === "success" && !inProgress(item);
}

export function inView(item: Item, view: View): boolean {
  switch (view) {
    case "progress":
      return inProgress(item);
    case "attention":
      return needsAttention(item);
    case "done":
      return isDone(item);
    default:
      return true;
  }
}

export interface Filters {
  view: View;
  query: string;
  repo: string; // "" is every repository
  role: string; // "" is every role
}

// matchesFilters applies the tab, the search, and the two selects together. The search
// reads a title or a number, and a leading "#" is allowed, so "#264" finds 264.
export function matchesFilters(row: Row, filters: Filters): boolean {
  const { item } = row;
  if (!inView(item, filters.view)) return false;
  const query = filters.query.trim().toLowerCase();
  if (query !== "") {
    const number = query.replace(/^#/, "");
    const title = (item.subject.title ?? "").toLowerCase();
    if (!title.includes(query) && !String(item.subject.number).includes(number)) {
      return false;
    }
  }
  if (filters.repo !== "" && item.subject.repo !== filters.repo) return false;
  if (filters.role !== "" && !allRuns(item).some((run) => run.role === filters.role)) {
    return false;
  }
  return true;
}

// The repositories the Repository select offers: the ones the rows are in, so the select
// never offers a repository with nothing under it.
export function repoOptions(rows: Row[]): string[] {
  return [...new Set(rows.map((row) => row.item.subject.repo))].sort((a, b) =>
    a.localeCompare(b),
  );
}

// The roles the Role select offers: the ones the runs carry, the known hand-off roles
// first in their order, then anything else alphabetically.
export function roleOptions(rows: Row[]): string[] {
  const roles = new Set<string>();
  for (const row of rows) {
    for (const run of allRuns(row.item)) roles.add(run.role);
  }
  return [...roles].sort(
    (a, b) => roleRank(a) - roleRank(b) || a.localeCompare(b),
  );
}

function roleRank(role: string): number {
  const index = ROLE_ORDER.indexOf(role);
  return index === -1 ? ROLE_ORDER.length : index;
}

// The summary strip's numbers. Agent time and spend add each row's threadTotals, so the
// strip and the rows under it are the same money added two ways: every run counted once —
// each issue's own, and each pull request nested under it on its own — and only a run the
// hub could not price making the spend unknown rather than a short total. A repository
// total is where everything meets, so the sum here equals the sum of the repositories'.
export interface Totals {
  threads: number;
  repos: number;
  inProgress: number;
  agentMs: number;
  spendUsd: number;
  spendKnown: boolean;
}

export function totalsOf(rows: Row[]): Totals {
  const repos = new Set<string>();
  let inProgressCount = 0;
  let agentMs = 0;
  let spendUsd = 0;
  let spendKnown = true;
  for (const row of rows) {
    repos.add(row.item.subject.repo);
    if (inProgress(row.item)) inProgressCount += 1;
    const totals = threadTotals(row.item);
    agentMs += totals.durationMs;
    // A thread nobody ran has no cost to know; only a run the hub could not price makes
    // the sum unknown.
    if (totals.runs === 0) continue;
    if (totals.costUsd !== null) spendUsd += totals.costUsd;
    else spendKnown = false;
  }
  return {
    threads: rows.length,
    repos: repos.size,
    inProgress: inProgressCount,
    agentMs,
    spendUsd,
    spendKnown,
  };
}

// The CSV the Export button writes: the rows the page is filtered to, not just the page
// shown. The columns say what the table says, so a spreadsheet and the screen agree — runs,
// agent time and cost are the thread's totals, nested pulls included, each run counted once.
// Cost is a plain number of dollars, empty when the hub could not price the thread or
// nothing ran on it, so a spreadsheet can add it up rather than trip over a dash.
const CSV_HEADER = [
  "kind",
  "number",
  "title",
  "repo",
  "status",
  "runs",
  "agent time",
  "cost",
  "last activity",
];

export function toCsv(rows: Row[]): string {
  const lines = [CSV_HEADER.join(",")];
  for (const { item } of rows) {
    const runs = allRuns(item);
    const totals = threadTotals(item);
    lines.push(
      [
        item.subject.kind === "pull" ? "pull" : "issue",
        item.subject.number,
        item.subject.title ?? "",
        item.subject.repo,
        statusOf(newestRun(runs)).label,
        totals.runs,
        formatDuration(totals.durationMs),
        totals.costUsd !== null ? totals.costUsd.toFixed(2) : "",
        item.lastActivity,
      ]
        .map(csvCell)
        .join(","),
    );
  }
  return `${lines.join("\r\n")}\r\n`;
}

// csvCell quotes a value that holds a comma, a quote or a line break, and doubles its
// quotes. A value that begins with = + - or @ is prefixed with an apostrophe: titles are
// written by people outside the admin's team, and a spreadsheet would read a leading "="
// as a formula.
export function csvCell(value: string | number): string {
  let text = String(value);
  if (/^[=+\-@\t\r]/.test(text)) text = `'${text}`;
  return /[",\r\n]/.test(text) ? `"${text.replace(/"/g, '""')}"` : text;
}
