# Work view

The work view is the answer to "what is AInsel doing on GitHub, and what is it costing me": repositories → the issues and pull requests in each → the runs that touched them, with duration, cost and the GitHub page to open.

Two rules shape everything below.

**Only work AInsel touched.** The view is built from the runs AInsel recorded, read over the hub as _you_ (the caller's credential goes back to the hub, so the hub's own group filtering decides what you may see). It never contacts GitHub, so it cannot list a thread no run was about. Which agents are in scope at all is set by the **observed groups**: the caller's agent list, filtered by the stored group names, and nothing else.

**One GitHub, configured once.** Every link is built from the deployment's target — `target.kind` and `target.host`, the chart's answer: `<web>/<owner>/<repo>`, `<web>/<owner>/<repo>/issues/<n>`, `<web>/<owner>/<repo>/pull/<n>`, where `<web>` is `https://github.com` or `https://<ghes host>`. (`pull` is the path GitHub serves; `pulls` only redirects to it.) A subject's kind picks which of the two numbered pages a run links to. When the target has no web address to build from — an enterprise target with an empty host — every URL comes back empty and the console renders the name as plain text rather than a link to nowhere.

## Where the data comes from

One read path, shared by the API routes and the MCP tools, so a page and a tool cannot show two pictures of one week:

1. the store says which AInsel groups are observed, and the hub's agent list — read as the caller — says which agents live in them, with the role each display name spells (`refiner`, `developer`, `reviewer` from the name suffix; a name with no suffix has an empty role and is still listed). An agent named in two observed groups is named once. The same read attaches that display name to each run as `agentName`, falling back to its agent id;
2. `GET /api/v1/invocations?since=…` gives the runs — **one** filtered listing for the whole set of agent ids, rather than a query per agent. A caller with no observed group asks the hub nothing at all, and the answer carries the additive `reason` that says so;
3. each run's event (`GET /api/v1/events/{id}`) says what it was about — its subject. The subject is cached in the plugin's own store (the `event_subjects` table): an event's payload never changes, so an event the plugin has read once is never fetched again — the hub is asked only for events the store has never seen, and an event the hub has already thrown away is cached as "no subject", because that answer is final too. Subjects older than any page's window (45 days) are pruned by a periodic pass; a cache that cannot be read or written is logged, never a failed page;
4. `GET /api/v1/observability/metrics/tokens/by-event?range=7d` prices them — only for pages that show a price. The Now page asks for no costs and never calls this endpoint: a run that has not finished has no cost to show, and none can honestly be read as zero.

The events behind a page are read in parallel — at most eight at a time, alongside the cost read — so a page of two hundred runs is a few round trips, not two hundred.

The default window is the last 30 days; `?since=7d` or `?since=2026-10-01T00:00:00Z` narrows it, and anything else is refused rather than silently read as the default.

## How runs become threads

`work.Build` groups runs — pure functions over what the hub said, no GitHub call:

- one **item** per issue or pull request (per `repo` + number + kind), with its runs, newest first;
- every pull request **nested under the issue it references**, one level deep: a link names an issue, so a pull is never filed under another pull;
- items gathered per **repository**, and everything sorted by most recent activity — for an item that exists only to hold pull requests, that is the newest activity of one of them, so a thread someone just pushed to is not sorted as if nothing had happened to it.

Which issue a pull belongs to is read from three places, in the order the author stated it most explicitly. The first one that names a usable number wins:

1. **A closing keyword in the body** — GitHub's set: `close`/`closes`/`closed`, `fix`/`fixes`/`fixed`, `resolve`/`resolves`/`resolved`, followed by `#<n>`. Case-insensitive and whole-word, so "Discloses #5" closes nothing. A body that opens `Closes #0, fixes #30` still links 30 — an unusable number passes on rather than spending the source.
2. **A Conventional-Commit scope in the title** — `feat(#264): search the word list`. Anchored at the start: a `#264` elsewhere in the title is a mention, not a filing.
3. **A numbered branch** — `fix/896-configuration-summary`. The dash after the number is required; it is what tells "896" the issue from "896" that happens to sit in a branch name.

None of them matched → the pull is a thread of its own at repository level, not filed under issue 0 or a phantom issue. A number that cannot be an issue (`#0`, a run of digits GitHub would not serve) never links. Within a repository, issues and pull requests share GitHub's single number space, so the kind, not the number, decides whether a link goes to `/issues/<n>` or `/pull/<n>`.

A run whose subject has no number, or no reading at all (a push, a release, anything these rules cannot name), is about no page on GitHub and is dropped rather than shown as a thread you cannot open.

## Totals, and the difference between zero and unknown

- **Duration** — the finished runs' time, summed. A run that has not ended has no finished duration to contribute.
- **Thread totals add the nested pulls in.** A row's runs, agent time and cost are the item's own numbers plus each pull request nested under it, every run counted once (`threadTotals`, `ui/src/workThreads.ts`) — the same addition the summary strip makes, so the rows add up to the strip. A reviewer that ran on the pull request therefore shows in the row that links it, and an issue that exists only to hold its pulls shows what they cost. The repository total is where everything is added together — exactly once, nested pulls included.
- **Cost is measured over seven days, and no further.** `metrics/tokens/by-event` accepts a range of at most 7 days (AInsel [template issue #11](https://github.com/ainsel-project/ainsel-plugin-template/issues/11)), so a run whose event is older than that has no cost to read. It answers `costUsd: null` / `costKnown: false` and the view draws **"—"** — never `$0`, because a bill that quietly contains an unmeasured run is a lie about a cheap week.
- **An unmeasured run makes its parent unknown too.** A thread, an item, a repository or a filtered set whose runs include an unknown one reports its total as unknown (`costKnown: false`), not as the sum of what happened to be measurable. A thread no agent ran has nothing to price either, and reads "—" rather than `$0.00`.
- A hub that cannot answer the metrics call at all (no log store, observability down) gives no costs rather than a failed list: the list is a shorter truth, and everything in it reads as unknown anyway.

## What is in the console

- **Live** (`/p/github/now`) — a self-updating board of the last 24 hours, refetched every 30 seconds: band counts (agents working, running, waiting, runs and agent time in the window), an hour-by-hour strip of run starts, agent time split by role, one row per agent with a timeline of its day and the thread it holds right now, and queues of what is waiting, working and just finished. It draws from `/api/work?since=1d` alone — one fetch, one moment — so the queues and the timelines can never disagree. Active runs are what the waiting and working queues show: a failed attempt whose task the hub is still retrying reads as running (queued while the task waits for its next attempt), because the work is not over. A run whose event has already left the hub still shows — it is still happening — but with no subject and so no URL: the honest answer is that nothing says where it is.
- **Issues & PRs** (`/p/github/work`) — one row per thread (an issue, or a pull request that names no issue), sorted by most recent activity across repositories. The header carries a **Period** select (last 24 hours, 7 days or 30 days, default 30) that re-fetches `/work` with its `since` parameter, and an **Export CSV** button that writes the threads the page is filtered to, not just the rows on screen — runs, agent time and cost are the thread's totals, the same numbers the row shows, and cost is a plain number of dollars, empty where the hub could not price the thread, so a spreadsheet can add it up. Above the table is a summary strip — threads, repositories, threads in progress, agent time and spend — counted off the same payload the table draws from. The view tabs (All, In progress, Needs attention, Done) count and filter by rule: _in progress_ is any run queued or running on the thread, _needs attention_ is a newest run that failed or timed out, _done_ is a newest run that succeeded with nothing still going. A search box matches a title or a number, and the Repository and Role selects are offered from the data. Each row shows the thread's **hand-off** through refine, develop and review, one segment per role coloured by that role's newest run (done, in progress, queued, failed, or not started), with a label naming the furthest stage — "Review · in progress". The linked pulls sit in the Linked PRs cell as links, the status pill reads the newest run, and the row carries the thread's run count, agent time and cost — the item's own plus each nested pull's, every run counted once — and the last activity. The grouping above is how the payload is built; the nesting stays inside the row rather than as nested blocks.

  The table pages client-side — the single `/work` fetch holds every row, so a page is a slice of the sorted list, not another request. The footer reads "Showing X–Y of Z threads" with a rows-per-page select (25, 50 or 100) and icon Previous/Next buttons; any change to a tab, a filter or the page size returns to page one. The summary strip and the tab counts always count the full list, not just the page shown.

  Clicking a row, or its title, opens the thread in a **side panel** beside the table: its status, cost and agent time, run count and last activity, a run history newest first (role, status, agent, when, duration, cost, run id), and its linked pull requests, each of which opens in the same panel — a pull opened from its issue links back to it. The panel draws from the row already loaded, so it costs no request. Its cost, agent time and run count are the thread's totals — the same numbers the row shows, so the panel and the row that opened it never disagree; for an issue with nested pulls a line under the cards keeps the split visible, the item's own figures and then each pull's. The summary strip's agent time and spend add each row's thread totals — each item once, nested pulls included — and an unmeasured run makes the spend read "—" with a note, as the totals rule above requires.

  When nothing is observed, the page says why: the payload's `reason` is shown, with a link to the Settings page where the groups are set.

Both pages read the work routes, reached through the hub as `/api/v1/plugins/github/api/…` — the console's SDK client is bound to that mount, so a console served under a sub-path still works.

## Same reads over MCP

`list_work` (filter by `repo`, by `agent` **id**, by `since`) and `get_work_item` (`repo` + `number`) answer from this same service and never from GitHub. Operators reach them as `github_list_work` / `github_get_work_item`; agents by their bare names. A call with no forwarded credential is refused rather than answered as the plugin. See [mcp-tools.md](mcp-tools.md).

## The one thing that drops runs, and why

**A run whose event is past AInsel's retention leaves the work view.** `GET /api/v1/events/{id}` answers 404 once the hub has garbage-collected the payload, so nothing here can say what the run was about, and a subject with nothing in it links to nothing. Such a run is dropped.

This is the missing durable run subject — AInsel **addition 2**. Once the hub keeps a run's subject past the event's retention, the run keeps its place in the view (with a placeholder subject) instead of disappearing, and a month-old thread stops vanishing from a 30-day window just because its trigger event was older than the event retention.

Neither of these affects the runs themselves: the invocations, their agents, statuses and durations stay in AInsel. It is the GitHub half of the picture — the link, and the grouping under a thread — that goes quiet for them.
