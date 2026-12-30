# Live Board

The **Live** page is the answer to "what are my agents doing right now, and what went wrong in the last
day?" It is one fetch, redrawn every 30 seconds, over the last 24 hours of the observed groups' work.

## What is on it

Six figures across the top:

| Figure           | What it counts                                        | Sub-line                                           |
| ---------------- | ----------------------------------------------------- | -------------------------------------------------- |
| Active agents    | agents with a run running or queued, out of the fleet | `X running · Y waiting`                            |
| Queued runs      | runs waiting for a slot                               | oldest waiting, or "Nothing waiting"               |
| Runs · 24h       | runs started in the window                            | `N failed`                                         |
| Success rate     | finished runs that did not fail                       | "Of N finished runs"                               |
| Agent time · 24h | wall-clock time the agents spent, by role             | median run duration                                |
| Spend · 24h      | what those runs cost                                  | "Excludes N unpriced runs" — never counted as zero |

Then four panels:

- **Throughput** — runs started per hour over the last 24 hours, stacked by role. A gap at 03:00 is
  nobody opening issues, not a broken board.
- **Agent time by role** — where the day's minutes went.
- **Agent fleet**, most recently active first. Each row: the agent with its role's colour, a status
  (`Running`, `Queued`, `Last run failed`, `Idle`), the thread it is on now with its repo, status and age,
  and a timeline strip of its last 24 hours with runs painted in their role's colour.
- **Run queue** — three tabs: `Running (n)`, `Queued (n)`, `Recently finished (n)`, capped at the six most
  recent finished runs. Waiting runs sort oldest first: the one that has waited longest is the one worth
  looking at.

If anything failed and ended within the last hour, a notice at the top says so — `1 run failed in the last
hour.` — and names the agent and the thread it stopped on.

## Where the numbers come from

One request: `GET /api/work?since=1d`, the same read the work view uses. From it:

- **Which runs count** — only runs of agents whose group is on the **observed groups** list, read as the
  caller. An agent in no observed group is not on this board, and neither is work from a GitHub nobody
  observes. An agent with no role in its name is on the board with an empty role.
- **Which issue or pull a run is about** — the event's subject, read from the plugin's own subject cache. A
  subject the plugin has read once is never fetched again; an event the hub has already discarded is cached
  as "no subject", because that answer is final too.
- **Cost** — priced here, unlike `/api/now` (the endpoint behind the console's small status slot), which asks
  for no costs at all. A run whose cost the hub could not price counts as unpriced, and is named as such in
  the Spend sub-line rather than added as zero.
- **Which name an agent has** — each run's `agentName` is the display name from the same hub agent list that
  scopes the board. The fleet, run queue and failure notice use it; avatar initials come from it too. The
  agent id still groups the runs and remains the fallback when the hub has no display name for it.

The page refetches every 30 seconds — slow enough to be cheap, fast enough that a run is not stale by the
time you notice it. **Pause** stops the refetching and greys the dot; the header always says
`Live · updated Ns ago` or `Paused · updated Ns ago`, on a clock that ticks even between fetches. Nothing is
pushed to the browser.

## When it is empty, or wrong

| What you see               | What it means                                                                                         |
| -------------------------- | ----------------------------------------------------------------------------------------------------- |
| "Could not reach work API" | The plugin could not read the hub — the hub is unreachable, or `hub.url` is not set                    |
| The `reason` says no groups are observed | The observed-groups list is empty — set it in **GitHub → Settings** or with `observe_update` |
| No agents, no runs         | The observed groups hold no agents you can see, or no run happened in the last 24 hours                |
| A run with no thread link  | Its event is past the hub's retention, so the subject is gone. The run is real; the page is not        |
| Spend reads `—`            | Nothing in the window has a price yet — not that the work was free                                     |
| A run older than 7 days    | No cost is readable for it (`metrics/tokens/by-event` accepts at most a 7-day range), so it shows `—`  |

Cost, duration and thread are all read from AInsel's record of runs. GitHub is not consulted for this page —
which is why a run that died before it wrote anything still appears, and why a pull merged by hand without an
AInsel run never does.

## The same data from chat

From chat, the same data is `github_list_work` and `github_get_work_item`
([Work View](work-view#same-reads-over-mcp)).
