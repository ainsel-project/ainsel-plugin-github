// API types for the GitHub plugin's work backend routes.
// The paths are relative to the plugin's own mount: the console's api client
// (usePluginContext().api) is already bound to /api/v1/plugins/github/api, so
// a call asks for "/now", never for a path with the plugin id spelled into it.
// These shapes mirror internal/api/work.go, the plugin's own contract: a
// duration goes out in milliseconds, a cost nobody measured goes out as null
// (costKnown says which it was), and a list that is empty arrives as an empty
// list rather than a missing one.

import type { HttpClient } from "@ainsel/plugin-sdk";

// --- The observed groups, the plugin's one setting. GET and PUT /observe are
// the list the MCP tools `observe_get` / `observe_update` write too, and the
// Settings page is the console's half of it.

// The console's HTTP client rejects with an Error that also carries the HTTP
// `status` and, when the response body parsed as JSON, that body. A catch
// parameter is `unknown` in strict TypeScript, so every handler that reads one
// of these goes through this accessor instead of annotating the parameter
// `any` — the shape the client actually answers, in one place.
export interface ApiError {
  status?: number;
  body?: Record<string, unknown>;
  message?: string;
}

// Reads a thrown value as the shape above. Never throws: a value that is not
// an Error still answers, with only the fields it happens to carry.
export function asApiError(err: unknown): ApiError {
  return (err ?? {}) as ApiError;
}

// ObserveResponse is what GET /observe answers: the observed group names, sorted
// and complete, and the warnings for the caller — each a stored group no agent
// in the caller's own agent list lives in. Both lists are always present.
export interface ObserveResponse {
  groups: string[];
  warnings?: string[];
}

// PutObserveResponse is what PUT /observe answers: the stored names, plus a
// warning for each group in which the caller's agent list shows no agent — a
// typo, or a group not created yet. Every name is stored as given; the warnings
// are the "check this" half of the answer, not a refusal.
export interface PutObserveResponse {
  groups: string[];
  warnings?: string[];
}

// getObserve reads the observed groups. It is a read of the plugin's own store,
// so it answers for any caller with a credential.
export function getObserve(api: HttpClient): Promise<ObserveResponse> {
  return api.get<ObserveResponse>("/observe");
}

// putObserve replaces the whole observed list — a save is the list, not an
// addition to it. It is admin-only: a refusal carries the HTTP `status` and the
// API's own message on the error, and nothing stored moves.
export function putObserve(api: HttpClient, groups: string[]): Promise<PutObserveResponse> {
  return api.put<PutObserveResponse>("/observe", { groups });
}

export interface Subject {
  repo: string; // "owner/repo"
  number: number;
  kind: string; // "issue" or "pull"
  title?: string;
  branch?: string;
  // Body is the text the run was handed: the issue or pull body, or the
  // comment a run was answering.
  body?: string;
}

// Run is one AInsel run.
export interface Run {
  id: string;
  agent: string; // the agent's id (ruling C3), not its display name
  agentName?: string; // the display name resolved by the work API; the id is the fallback
  role: string;
  status: string;
  connector: string;
  start: string; // ISO8601
  // End is absent on a run that has not finished.
  end?: string; // ISO8601
  // DurationMs is absent on a run that has not finished: zero would read as
  // a run that ended the moment it started.
  durationMs?: number;
  // CostUsd is null whenever CostKnown is false — a cost nobody measured is
  // not $0 (ruling C6).
  costUsd?: number | null;
  costKnown: boolean;
  subject: Subject;
  // URL is the thread's page on GitHub (github.com or the install's GHES
  // host).
  url: string;
  // IssueURL is the issue a run's pull request closes, when the pull says
  // which. The now route carries it; item views already show the nesting.
  issueUrl?: string;
}

// Item is an issue or pull request the agents worked on.
export interface Item {
  subject: Subject;
  url: string;
  runs: Run[];
  // DurationMs is the item's finished runs' time added together, in
  // milliseconds.
  durationMs: number;
  costUsd?: number | null;
  costKnown: boolean;
  lastActivity: string; // ISO8601
  // PRs are the pulls filed under this issue, empty on a pull. Never null.
  prs: Item[];
}

// Repo is a repository's work.
export interface Repo {
  repo: string; // "owner/repo"
  url: string;
  items: Item[];
  costUsd?: number | null;
  costKnown: boolean;
}

// WorkResponse is what GET /work returns. `reason` is the additive empty-answer
// reason: absent unless the answer is empty and there is something to say about
// it — today, that no group is observed yet, which is the Settings page's answer
// to give.
export interface WorkResponse {
  repos: Repo[];
  reason?: string;
}

// NowResponse is what GET /now returns. `reason` carries the same explanation
// on an empty runs list.
export interface NowResponse {
  runs: Run[];
  reason?: string;
}

// ItemResponse is what GET /work/{owner}/{repo}/{number} returns.
export interface ItemResponse {
  item: Item;
}

// WorkApi is the slice of the SDK's HttpClient the UI uses for the work
// endpoints. The console's client answers for it; a component test answers for
// it through the SDK mock's api.
export interface WorkApi {
  get(
    path: string,
    init?: { query?: Record<string, string> },
  ): Promise<NowResponse | WorkResponse | ItemResponse>;
}

