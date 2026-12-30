import {
  Button,
  Notice,
  Panel,
  RegisterTable,
  Tabs,
  Tag,
  usePluginContext,
} from '@ainsel/plugin-sdk'
import { useEffect, useState } from 'react'
import type { Repo, Run, WorkResponse } from './api'
import { DASH, formatCost, formatDuration, formatRelative, formatSince } from './format'

// LivePage is the manifest's page "/now" ("Live"), the board that replaces the
// old Active-runs list. Where the work page answers "what happened on which
// thread", this page answers "what are the agents doing": a self-updating floor
// of the last day of work — the headline figures, a failure called out when one
// just happened, an hour-per-hour strip of activity split by role, one row per
// agent with its timeline and what it holds right now, and the queue of what is
// waiting, working, and just finished.
//
// It reads one endpoint — /work with a one-day window — rather than /work plus
// /now: the work response already carries the queued and running runs (only
// the work page hides them behind its grouping), and a board assembled from
// two fetches can show a run as both working and finished for the few seconds
// the two answers disagree. One fetch, one moment.
//
// The page re-fetches every REFRESH_MS until paused. There is no server push,
// and the hub polls the same way one level up; a board that lies about the last
// thirty seconds is still the freshest honest answer available.

// The window the whole floor covers: numbers, strip, split, timelines.
// One day, because the page is "what are the agents doing", and a run from
// last Tuesday is not what an agent is doing.
const WINDOW_MS = 24 * 60 * 60 * 1000
const HOUR_MS = 60 * 60 * 1000

// How often the board refetches. Slow enough that the page costs about
// nothing while open, fast enough that "live" is not a stretch.
const REFRESH_MS = 30_000

// The statuses that mean a run has not finished. Same pair the backend's
// work.Active keeps; the board's queues split them into waiting and working.
const STATUS_QUEUED = 'queued'
const STATUS_RUNNING = 'running'

// The statuses that end a run without success. The backend's invocation
// statuses are queued, running, success, failure and timeout (internal/work):
// a timeout is a run the hub gave up on, so it reads as a failure here.
const FAILED_STATUSES = ['failure', 'timeout']

// How many finished runs the "Recently finished" tab lists, newest first.
const RECENT_LIMIT = 6

type QueueTab = 'running' | 'queued' | 'finished'
type AgentStatus = 'running' | 'queued' | 'failed' | 'idle'

// Each role gets a colour, and the same colour means the same thing in every
// band: the strip carries roles, and so do the split bar, the timelines and the
// queue rows. A role the plugin does not know (an install may add its own) still
// draws — in the idle grey — rather than vanishing from the board because nobody
// anticipated it.
// Each colour is a console theme token behind a plugin-level name, so the
// console's theme moves every hue on the board and an operator can still
// re-point one role (`--live-developer: …`) without touching the bundle. No
// literal colours: the bundle test refuses anything the theme cannot move.
const ROLE_COLORS: Record<string, string> = {
  refiner: 'var(--live-refiner, var(--warn))',
  developer: 'var(--live-developer, var(--signal))',
  reviewer: 'var(--live-reviewer, var(--stale))',
}
const ROLE_OTHER = 'var(--ink-4)'

function roleColor(role: string): string {
  return ROLE_COLORS[role] ?? ROLE_OTHER
}

// roleRank orders the known roles first, in the order the table lists them, and
// any role the plugin does not know after them.
function roleRank(role: string): number {
  const known = Object.keys(ROLE_COLORS)
  const index = known.indexOf(role)
  return index === -1 ? known.length : index
}

// roleLabel capitalises a role's name for a person: `developer` reads `Developer`.
function roleLabel(role: string): string {
  return role.charAt(0).toUpperCase() + role.slice(1)
}

// Flatten the response to bare runs. The nested pull requests are worked runs
// like any other, so they join the board beside their parent issue rather than
// hiding inside it.
function flattenRuns(repos: Repo[]): Run[] {
  const runs: Run[] = []
  for (const repo of repos) {
    for (const item of repo.items) {
      runs.push(...item.runs)
      for (const pr of item.prs) {
        runs.push(...pr.runs)
      }
    }
  }
  return runs
}

function isActive(run: Run): boolean {
  return run.status === STATUS_QUEUED || run.status === STATUS_RUNNING
}

function isFailed(run: Run): boolean {
  return FAILED_STATUSES.includes(run.status)
}

// CostSummary is what a set of runs cost as far as anyone measured it. A run
// whose cost the hub could not price is counted as unpriced, never as zero: the
// total is the sum of what is known, and the unpriced count says how much of the
// day that sum leaves out.
interface CostSummary {
  usd: number
  priced: number
  unpriced: number
}

function summarizeCost(runs: Run[]): CostSummary {
  const summary: CostSummary = { usd: 0, priced: 0, unpriced: 0 }
  for (const run of runs) {
    if (run.costKnown && run.costUsd !== null && run.costUsd !== undefined) {
      summary.usd += run.costUsd
      summary.priced += 1
    } else {
      summary.unpriced += 1
    }
  }
  return summary
}

// successLabel says what share of the finished runs did not fail. Nothing
// finished means there is no share to report: a dash, not a 100% nobody earned.
function successLabel(succeeded: number, finished: number): string {
  if (finished === 0) return DASH
  const ratio = (succeeded / finished) * 100
  return ratio === 100 ? '100%' : `${ratio.toFixed(1)}%`
}

// initials is the two letters an agent's avatar carries: the first letter of its
// first and last words, so `Developer 1` reads `D1` and `github-developer-demo`
// reads `GD`.
function initials(name: string): string {
  const words = name.split(/[\s_-]+/).filter(Boolean)
  const letters =
    words.length > 1 ? `${words[0][0]}${words[words.length - 1][0]}` : name.slice(0, 2)
  return (letters || '?').toUpperCase()
}

// One row of the agents table: what the agent is, what it holds now, how its
// day went, and the runs its timeline is drawn from.
interface AgentRow {
  agent: string
  roles: string[]
  status: AgentStatus
  current: Run | null
  runs: Run[]
  durationMs: number
  finished: number
  succeeded: number
  cost: CostSummary
}

// groupAgents builds one row per agent, ordered by its most recent activity,
// so whoever just did something sits at the top even if its run finished.
// An agent's status is what it is doing now if anything, else how its last
// finished run ended: a running run outranks a queued one, and a queued one
// outranks a failure that is already in the past.
function groupAgents(runs: Run[]): AgentRow[] {
  const byAgent = new Map<string, Run[]>()
  for (const run of runs) {
    const owned = byAgent.get(run.agent) ?? []
    owned.push(run)
    byAgent.set(run.agent, owned)
  }
  const rows: AgentRow[] = []
  for (const [agent, owned] of byAgent) {
    owned.sort((a, b) => new Date(b.start).getTime() - new Date(a.start).getTime())
    const running = owned.find((run) => run.status === STATUS_RUNNING) ?? null
    const queued = owned.find((run) => run.status === STATUS_QUEUED) ?? null
    const finishedRuns = owned.filter((run) => !isActive(run))
    const lastFinished = finishedRuns[0] ?? null
    const status: AgentStatus = running
      ? 'running'
      : queued
        ? 'queued'
        : lastFinished && isFailed(lastFinished)
          ? 'failed'
          : 'idle'
    rows.push({
      agent,
      roles: [...new Set(owned.map((run) => run.role))],
      status,
      current: running ?? queued,
      runs: owned,
      durationMs: owned.reduce((total, run) => total + (run.durationMs ?? 0), 0),
      finished: finishedRuns.length,
      succeeded: finishedRuns.filter((run) => !isFailed(run)).length,
      cost: summarizeCost(owned),
    })
  }
  rows.sort((a, b) => new Date(b.runs[0].start).getTime() - new Date(a.runs[0].start).getTime())
  return rows
}

// HourBin is one hour of the strip: how many runs started in it, and how many
// of each role those were, so the bar can be stacked by role.
interface HourBin {
  total: number
  byRole: Record<string, number>
}

// runsPerHour buckets run *starts* into 24 hourly bins, oldest first, for the
// strip. Starts rather than finishes: the board shows work being made, and
// a run still going at the end of the window is work that began.
function runsPerHour(runs: Run[], now: number): HourBin[] {
  const bins: HourBin[] = Array.from({ length: 24 }, () => ({ total: 0, byRole: {} }))
  for (const run of runs) {
    const age = now - new Date(run.start).getTime()
    if (age < 0 || age >= WINDOW_MS) continue
    const bin = bins[23 - Math.floor(age / (WINDOW_MS / 24))]
    bin.total += 1
    bin.byRole[run.role] = (bin.byRole[run.role] ?? 0) + 1
  }
  return bins
}

// roleSplit adds up finished run time per role for the split bar. A run that
// has not ended contributes nothing: its time is not known yet, and guessing
// it from "still going" would inflate the role of whatever is running when the
// page loads.
function roleSplit(runs: Run[]): { role: string; ms: number }[] {
  const byRole = new Map<string, number>()
  for (const run of runs) {
    if (run.durationMs === undefined) continue
    byRole.set(run.role, (byRole.get(run.role) ?? 0) + run.durationMs)
  }
  return [...byRole.entries()].map(([role, ms]) => ({ role, ms })).sort((a, b) => b.ms - a.ms)
}

// recentFailures lists the runs that failed and ended within the last hour,
// newest first. The banner is for a failure someone may still be looking for; an
// older one is history the fleet table already shows.
function recentFailures(runs: Run[], now: number): Run[] {
  return runs
    .filter((run) => isFailed(run) && now - new Date(run.end ?? run.start).getTime() < HOUR_MS)
    .sort((a, b) => new Date(b.end ?? b.start).getTime() - new Date(a.end ?? a.start).getTime())
}

// medianMs is the middle finished run's time, the figure a person means by
// "a typical run". Null when nothing has finished to measure.
function medianMs(values: number[]): number | null {
  if (values.length === 0) return null
  const sorted = [...values].sort((a, b) => a - b)
  const middle = Math.floor(sorted.length / 2)
  return sorted.length % 2 === 1 ? sorted[middle] : (sorted[middle - 1] + sorted[middle]) / 2
}

// kindLabel names a run's thread the way the work page names it: `PR` or `Issue`.
function kindLabel(run: Run): string {
  return run.subject.kind === 'pull' ? 'PR' : 'Issue'
}

// subjectLabel names a run's thread the way the work page names it: `PR #7` or
// `Issue #12`, so the two screens read as one product.
function subjectLabel(run: Run): string {
  return `${kindLabel(run)} #${run.subject.number}`
}

// ThreadLink is a run's thread as it should read and behave: a link out to the
// issue or pull, opening in a new tab so the board stays put, and drawn as a
// link (underlined) rather than as text that only happens to have an href.
function ThreadLink({ run }: { run: Run }) {
  return (
    <a href={run.url} target="_blank" rel="noreferrer" className="github-item-link text-link">
      {subjectLabel(run)}
      {run.subject.title ? ` ${run.subject.title}` : ''}
    </a>
  )
}

// SubjectCell is a queue row's thread: its kind and number in muted type, then
// its title as the link. The title is what a person scans for, so it is the
// part that is a link; the number is the handle they quote.
function SubjectCell({ run }: { run: Run }) {
  const title = run.subject.title || subjectLabel(run)
  return (
    <span className="cluster gap-sm">
      <span style={{ color: 'var(--ink-3)', whiteSpace: 'nowrap' }}>
        {kindLabel(run)} #{run.subject.number}
      </span>
      <span
        style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap', minWidth: 0 }}
      >
        {run.url ? (
          <a href={run.url} target="_blank" rel="noreferrer" className="github-item-link text-link">
            {title}
          </a>
        ) : (
          title
        )}
      </span>
    </span>
  )
}

// statusLabel says a run's status in the words a person reads on the board.
// An unknown status is shown as the backend sent it rather than guessed at.
function statusLabel(status: string): string {
  switch (status) {
    case STATUS_QUEUED:
      return 'Queued'
    case STATUS_RUNNING:
      return 'Running'
    case 'success':
      return 'Succeeded'
    case 'failure':
      return 'Failed'
    case 'timeout':
      return 'Timed out'
    default:
      return status
  }
}

// statusVariant colours a run's status. Running is the healthy, live one; waiting
// is a warning only in the sense that someone may be waiting on it; a failure is
// an error; a finished success is quiet, because it is the expected end.
function statusVariant(status: string): 'default' | 'ok' | 'warn' | 'err' | 'stale' {
  switch (status) {
    case STATUS_RUNNING:
      return 'ok'
    case STATUS_QUEUED:
      return 'warn'
    case 'failure':
    case 'timeout':
      return 'err'
    case 'success':
      return 'default'
    default:
      return 'stale'
  }
}

// agentStatusLabel and agentStatusVariant say what an agent's row shows in the
// status column, in the same vocabulary as a run's.
const AGENT_STATUS: Record<
  AgentStatus,
  { label: string; variant: 'ok' | 'warn' | 'err' | 'stale' }
> = {
  running: { label: 'Running', variant: 'ok' },
  queued: { label: 'Queued', variant: 'warn' },
  failed: { label: 'Last run failed', variant: 'err' },
  idle: { label: 'Idle', variant: 'stale' },
}

// Timeline draws one agent's last day as a strip: a grey track with the
// agent's runs painted over it in their role's colour. Three faint quarter
// gridlines show where six hours fall, so a run can be placed without counting
// from the edge. Overlapping runs (an agent can be woken twice) simply paint
// over each other, oldest first.
function Timeline({ runs, now }: { runs: Run[]; now: number }) {
  const start = now - WINDOW_MS
  const segments = runs
    .map((run) => {
      const from = Math.max(new Date(run.start).getTime(), start)
      const to = run.end ? Math.min(new Date(run.end).getTime(), now) : now
      if (to <= from) return null
      return {
        key: run.id,
        x: ((from - start) / WINDOW_MS) * 480,
        width: Math.max(2, ((to - from) / WINDOW_MS) * 480),
        fill: roleColor(run.role),
      }
    })
    .filter((segment): segment is NonNullable<typeof segment> => segment !== null)
  return (
    <svg
      viewBox="0 0 480 12"
      preserveAspectRatio="none"
      role="img"
      aria-label="Agent activity over the last 24 hours"
      style={{ width: '100%', height: 12, display: 'block', minWidth: 120 }}
    >
      <rect x="0" y="3" width="480" height="6" rx="3" fill="var(--rule-soft)" />
      {[120, 240, 360].map((x) => (
        <line
          key={x}
          x1={x}
          x2={x}
          y1="0"
          y2="12"
          vectorEffect="non-scaling-stroke"
          style={{ stroke: 'var(--hair)', strokeWidth: 1 }}
        />
      ))}
      {segments.map((segment) => (
        <rect
          key={segment.key}
          x={segment.x}
          y="3"
          width={segment.width}
          height="6"
          rx="3"
          fill={segment.fill}
        />
      ))}
    </svg>
  )
}

// Throughput draws the day's starts as one bar per hour, each bar stacked by
// role in that role's colour, so a busy hour says which roles it was busy with.
// Every bar shares one scale, and the busiest hour fills the chart. A chart
// nobody can read is decoration, so the axis and a caption say what a bar is.
// Bars rather than a line: a single run in an hour is a real event worth a
// visible mark, and a line through a zero reads as "about half a run".
function Throughput({ bins, roles }: { bins: HourBin[]; roles: string[] }) {
  const peak = Math.max(1, ...bins.map((bin) => bin.total))
  return (
    <div className="github-live-throughput-chart">
      <div
        role="img"
        aria-label="Stacked bar chart of runs started per hour by role over the last 24 hours"
        style={{ position: 'relative', height: 160, borderBottom: '1px solid var(--hair)' }}
      >
        <div
          aria-hidden="true"
          style={{
            position: 'absolute',
            inset: 0,
            display: 'flex',
            flexDirection: 'column',
            justifyContent: 'space-between',
          }}
        >
          <div style={{ borderTop: '1px dashed var(--rule-soft)' }} />
          <div style={{ borderTop: '1px dashed var(--rule-soft)' }} />
          <div style={{ borderTop: '1px dashed var(--rule-soft)' }} />
          <div />
        </div>
        <div
          style={{
            position: 'absolute',
            inset: 0,
            display: 'flex',
            alignItems: 'flex-end',
            gap: 4,
          }}
        >
          {bins.map((bin, index) => (
            <div
              key={index}
              title={`${23 - index}h ago: ${bin.total} ${bin.total === 1 ? 'run' : 'runs'}`}
              style={{
                flex: '1 1 0',
                minWidth: 0,
                height: '100%',
                display: 'flex',
                flexDirection: 'column',
                justifyContent: 'flex-end',
              }}
            >
              <div
                style={{
                  height: `${(bin.total / peak) * 100}%`,
                  display: 'flex',
                  flexDirection: 'column-reverse',
                  gap: 1,
                  minHeight: 0,
                }}
              >
                {roles.map((role) =>
                  bin.byRole[role] ? (
                    <div
                      key={role}
                      style={{
                        flex: `${bin.byRole[role]} 0 0`,
                        background: roleColor(role),
                        borderRadius: 2,
                      }}
                    />
                  ) : null,
                )}
              </div>
            </div>
          ))}
        </div>
      </div>
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          fontSize: 11,
          color: 'var(--ink-3)',
          marginTop: 6,
        }}
      >
        <span>24h</span>
        <span>18h</span>
        <span>12h</span>
        <span>6h</span>
        <span>Now</span>
      </div>
      <p style={{ margin: '8px 0 0', fontSize: 12, color: 'var(--ink-3)' }}>
        Each bar is one hour; its height is the runs started in it —{' '}
        {peak === 1 ? 'one run in the busiest hour' : `up to ${peak} in the busiest hour`}.
      </p>
    </div>
  )
}

// LiveDot is the page's claim that it is watching: a green dot that pulses
// while the board is alive, and a still grey one once it is paused. The
// keyframes ride with the status because the plugin ships no stylesheet of its
// own and the dot is the only animation on the page.
function LiveDot({ paused }: { paused: boolean }) {
  return (
    <span
      className="github-live-dot"
      aria-hidden="true"
      style={{
        width: 8,
        height: 8,
        borderRadius: 4,
        background: paused ? 'var(--stale)' : 'var(--ok)',
        display: 'inline-block',
        flex: '0 0 auto',
        animation: paused ? 'none' : 'github-live-pulse 2s ease-in-out infinite',
      }}
    />
  )
}

// LiveStatus is the header's pill: green and pulsing while the board refreshes,
// grey once it is paused, with the age of the last answer either way. It ticks on
// its own clock because the board only renders when a fetch lands, and an "updated
// 12s ago" that froze between fetches would claim the numbers are fresher than
// they are.
function LiveStatus({ updatedAt, paused }: { updatedAt: number | null; paused: boolean }) {
  const [age, setAge] = useState('loading')
  useEffect(() => {
    const updateAge = () => {
      setAge(updatedAt === null ? 'loading' : `updated ${formatSince(Date.now() - updatedAt)} ago`)
    }
    updateAge()
    const timer = setInterval(updateAge, 1000)
    return () => clearInterval(timer)
  }, [updatedAt])
  return (
    <div className="cluster gap-xs">
      <style>{`@keyframes github-live-pulse{0%,100%{opacity:1}50%{opacity:.35}}`}</style>
      <Tag variant={paused ? 'stale' : 'ok'}>
        <LiveDot paused={paused} />
        {paused ? 'Paused' : 'Live'} · {age}
      </Tag>
    </div>
  )
}

// Kpi is one headline figure: its name, the number, and a line saying what the
// number is made of, so "97.4%" arrives with the count it was taken from.
function Kpi({ label, value, sub }: { label: string; value: string; sub: string }) {
  return (
    <Panel className="github-live-kpi">
      <div className="stack gap-xs">
        <span className="github-live-kpi-label text-sm text-soft text-strong">{label}</span>
        <b
          className="github-live-kpi-value"
          style={{
            fontSize: 26,
            lineHeight: '32px',
            fontWeight: 600,
            letterSpacing: '-0.02em',
            fontVariantNumeric: 'tabular-nums',
          }}
        >
          {value}
        </b>
        <span className="github-live-kpi-sub text-sm text-muted">{sub}</span>
      </div>
    </Panel>
  )
}

export function LivePage() {
  const { api, hub } = usePluginContext()
  const [runs, setRuns] = useState<Run[] | null>(null)
  const [agentNames, setAgentNames] = useState<Record<string, string>>({})
  const [error, setError] = useState<string | null>(null)
  // The empty answer's reason: the plugin only observes, so an empty board is
  // often an empty list of observed groups — the answer says so, and the page
  // shows it with the way to change it rather than a bare zero.
  const [reason, setReason] = useState<string | null>(null)
  const [updatedAt, setUpdatedAt] = useState<number | null>(null)
  const [paused, setPaused] = useState(false)
  const [tab, setTab] = useState<QueueTab>('running')

  useEffect(() => {
    // Paused, there is no interval to run. Pausing changes nothing else: the
    // numbers on screen stay as they were, and resuming fetches at once rather
    // than waiting out a whole period.
    if (paused) return
    let cancelled = false
    // Runs come from the plugin's own work route; agent display names come
    // from the hub, because a run carries the agent's id (ruling C3) and the
    // id is what identifies, not what a human reads. The two lists are read
    // apart and joined here: a hub that cannot answer the agent list costs
    // the board its names, not its numbers, so that read swallows its error
    // and the ids stay on show.
    const load = () => {
      api
        .get('/work', { query: { since: '1d' } })
        .then((response) => {
          if (cancelled) return
          const answer = response as WorkResponse
          setRuns(flattenRuns(answer.repos))
          setReason(answer.reason ?? null)
          setError(null)
          setUpdatedAt(Date.now())
        })
        .catch((err) => {
          if (!cancelled) setError(err.message)
        })
      hub
        .get('/agents', { query: { pageSize: '200' } })
        .then((body) => {
          if (cancelled) return
          const items =
            (body as { items?: { id?: string; displayName?: string }[] } | null)?.items ?? []
          const names: Record<string, string> = {}
          for (const entry of items) {
            if (entry?.id) names[entry.id] = entry.displayName || entry.id
          }
          setAgentNames(names)
        })
        .catch(() => {
          // Cosmetic: the ids name the agents well enough until the hub answers.
        })
    }
    load()
    const timer = setInterval(load, REFRESH_MS)
    return () => {
      cancelled = true
      clearInterval(timer)
    }
  }, [api, hub, paused])

  // agentName reads an agent the way a human would: its display name where the
  // hub has one, the id where it does not (a deleted agent whose runs outlived
  // it keeps an honest, if unreadable, name).
  const agentName = (id: string) => agentNames[id] ?? id

  if (error !== null) {
    return <p className="github-error">Could not reach work API</p>
  }
  if (runs === null) {
    return <p className="github-status">Loading...</p>
  }

  const now = new Date()
  const nowMs = updatedAt ?? now.getTime()
  const active = runs.filter(isActive)
  const running = active
    .filter((run) => run.status === STATUS_RUNNING)
    .sort((a, b) => new Date(b.start).getTime() - new Date(a.start).getTime())
  // Waiting runs sort oldest first: the one that has waited longest is the one
  // an operator is most likely to be asking about.
  const queued = active
    .filter((run) => run.status === STATUS_QUEUED)
    .sort((a, b) => new Date(a.start).getTime() - new Date(b.start).getTime())
  const finished = runs
    .filter((run) => !isActive(run))
    .sort((a, b) => new Date(b.end ?? b.start).getTime() - new Date(a.end ?? a.start).getTime())
  const agents = groupAgents(runs)
  const agentsWorking = agents.filter(
    (row) => row.status === 'running' || row.status === 'queued',
  ).length
  const runningAgents = agents.filter((row) => row.status === 'running').length
  const queuedAgents = agents.filter((row) => row.status === 'queued').length
  const totalMs = runs.reduce((total, run) => total + (run.durationMs ?? 0), 0)
  const split = roleSplit(runs)
  const splitTotal = split.reduce((total, part) => total + part.ms, 0)
  const bins = runsPerHour(runs, nowMs)
  const roles = [...new Set(runs.map((run) => run.role))].sort((a, b) => roleRank(a) - roleRank(b))
  const succeeded = finished.filter((run) => !isFailed(run)).length
  const failedCount = runs.filter(isFailed).length
  const cost = summarizeCost(runs)
  const failures = recentFailures(runs, nowMs)
  const oldestQueued =
    queued.length > 0 ? Math.min(...queued.map((run) => new Date(run.start).getTime())) : null
  const median = medianMs(
    finished.flatMap((run) => (run.durationMs === undefined ? [] : [run.durationMs])),
  )
  const queueRows =
    tab === 'running' ? running : tab === 'queued' ? queued : finished.slice(0, RECENT_LIMIT)
  const queueEmpty: Record<QueueTab, string> = {
    running: 'Nothing running.',
    queued: 'Nothing queued.',
    finished: 'Nothing finished yet.',
  }
  const queueTimeHeader: Record<QueueTab, string> = {
    running: 'Started',
    queued: 'Queued',
    finished: 'Finished',
  }

  const agentColumns = [
    {
      key: 'agent',
      header: 'Agent',
      width: 200,
      cell: (row: AgentRow) => {
        const name = agentName(row.agent)
        const color = roleColor(row.roles[0] ?? '')
        return (
          <span className="github-live-agent cluster gap-sm">
            <span
              aria-hidden="true"
              title={row.roles.map(roleLabel).join(', ')}
              style={{
                width: 28,
                height: 28,
                borderRadius: 14,
                background: `color-mix(in srgb, ${color} 14%, transparent)`,
                color,
                display: 'inline-flex',
                alignItems: 'center',
                justifyContent: 'center',
                fontSize: 11,
                fontWeight: 700,
                flex: '0 0 auto',
              }}
            >
              {initials(name)}
            </span>
            <span
              style={{
                fontWeight: 600,
                overflow: 'hidden',
                textOverflow: 'ellipsis',
                whiteSpace: 'nowrap',
              }}
            >
              {name}
            </span>
          </span>
        )
      },
    },
    {
      key: 'status',
      header: 'Status',
      width: 130,
      cell: (row: AgentRow) => {
        const status = AGENT_STATUS[row.status]
        return <Tag variant={status.variant}>{status.label}</Tag>
      },
    },
    {
      key: 'current',
      header: 'Current work',
      width: '24%',
      cell: (row: AgentRow) => {
        const run = row.current
        if (!run) return DASH
        return (
          <span className="stack gap-xs">
            <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
              {run.url ? <ThreadLink run={run} /> : subjectLabel(run)}
            </span>
            <span className="text-sm text-muted">
              {run.subject.repo} · {run.status} {formatSince(nowMs - new Date(run.start).getTime())}
            </span>
          </span>
        )
      },
    },
    {
      key: 'timeline',
      header: (
        <span className="cluster gap-sm between stretch">
          <span>Last 24 hours</span>
          <span style={{ fontWeight: 400, color: 'var(--ink-3)' }}>now</span>
        </span>
      ),
      cell: (row: AgentRow) => <Timeline runs={row.runs} now={nowMs} />,
    },
    {
      key: 'runs',
      header: 'Runs',
      align: 'right' as const,
      width: 70,
      cell: (row: AgentRow) => String(row.runs.length),
    },
    {
      key: 'success',
      header: 'Success',
      align: 'right' as const,
      width: 90,
      cell: (row: AgentRow) => {
        if (row.finished === 0) return DASH
        const label = successLabel(row.succeeded, row.finished)
        const low = (row.succeeded / row.finished) * 100 < 95
        return <span style={{ color: low ? 'var(--err)' : undefined }}>{label}</span>
      },
    },
    {
      key: 'time',
      header: 'Time',
      align: 'right' as const,
      width: 90,
      cell: (row: AgentRow) => (row.durationMs === 0 ? DASH : formatDuration(row.durationMs)),
    },
    {
      key: 'cost',
      header: 'Cost',
      align: 'right' as const,
      width: 110,
      cell: (row: AgentRow) => (
        <span>
          {formatCost(row.cost.usd, row.cost.priced > 0)}
          {row.cost.unpriced > 0 ? (
            <span className="text-sm text-muted"> · {row.cost.unpriced} unpriced</span>
          ) : null}
        </span>
      ),
    },
  ]

  const queueColumns = [
    {
      key: 'run',
      header: 'Run',
      width: 120,
      cell: (run: Run) => (
        <span
          title={run.id}
          style={{
            fontFamily: 'ui-monospace, SFMono-Regular, Menlo, monospace',
            fontSize: 12,
            color: 'var(--ink-2)',
          }}
        >
          {run.id.slice(0, 10)}
        </span>
      ),
    },
    {
      key: 'subject',
      header: 'Issue / PR',
      cell: (run: Run) => <SubjectCell run={run} />,
    },
    {
      key: 'repo',
      header: 'Repository',
      width: 160,
      cell: (run: Run) => <span className="text-soft">{run.subject.repo}</span>,
    },
    {
      key: 'agent',
      header: 'Agent',
      width: 180,
      cell: (run: Run) => (
        <span className="cluster gap-sm">
          <span
            aria-hidden="true"
            style={{
              width: 8,
              height: 8,
              borderRadius: 4,
              background: roleColor(run.role),
              flex: '0 0 auto',
            }}
          />
          <span style={{ overflow: 'hidden', textOverflow: 'ellipsis', whiteSpace: 'nowrap' }}>
            {agentName(run.agent)}
          </span>
        </span>
      ),
    },
    {
      key: 'when',
      header: queueTimeHeader[tab],
      width: 110,
      cell: (run: Run) => (
        <span style={{ color: 'var(--ink-2)', whiteSpace: 'nowrap' }}>
          {formatRelative(tab === 'finished' ? (run.end ?? run.start) : run.start, now)}
        </span>
      ),
    },
    {
      key: 'duration',
      header: 'Duration',
      align: 'right' as const,
      width: 100,
      cell: (run: Run) => {
        if (run.durationMs !== undefined) return formatDuration(run.durationMs)
        // A run still going has no recorded time yet; its duration so far is
        // how long it has been running. A queued run has not started, so it
        // has no duration at all.
        if (run.status === STATUS_RUNNING) {
          return formatDuration(Math.max(0, nowMs - new Date(run.start).getTime()))
        }
        return DASH
      },
    },
    {
      key: 'status',
      header: 'Status',
      width: 120,
      cell: (run: Run) => <Tag variant={statusVariant(run.status)}>{statusLabel(run.status)}</Tag>,
    },
  ]

  return (
    <div className="github-live-page stack">
      <div className="github-live-header cluster gap-sm between">
        <LiveStatus updatedAt={updatedAt} paused={paused} />
        <Button variant="default" size="sm" onClick={() => setPaused((value) => !value)}>
          {paused ? 'Resume' : 'Pause'}
        </Button>
      </div>

      {reason !== null && (
        <Notice variant="info">
          <span>{reason}</span>{' '}
          <a className="github-live-settings" href="settings">
            Settings
          </a>
        </Notice>
      )}

      {failures.length > 0 && (
        <Notice variant="err">
          <b>
            {failures.length === 1
              ? '1 run failed in the last hour.'
              : `${failures.length} runs failed in the last hour.`}
          </b>{' '}
          {agentName(failures[0].agent)}{' '}
          {failures[0].status === 'timeout' ? 'timed out on' : 'stopped on'}{' '}
          {failures[0].url ? <ThreadLink run={failures[0]} /> : subjectLabel(failures[0])}
          {failures.length > 1 ? `, and ${failures.length - 1} more.` : '.'}
        </Notice>
      )}

      <div
        className="github-live-stats"
        style={{
          display: 'grid',
          gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))',
          gap: 12,
        }}
      >
        <Kpi
          label="Active agents"
          value={`${agentsWorking} / ${agents.length}`}
          sub={`${runningAgents} running · ${queuedAgents} waiting`}
        />
        <Kpi
          label="Queued runs"
          value={String(queued.length)}
          sub={
            oldestQueued === null
              ? 'Nothing waiting'
              : `Oldest waiting ${formatSince(nowMs - oldestQueued)}`
          }
        />
        <Kpi label="Runs · 24h" value={String(runs.length)} sub={`${failedCount} failed`} />
        <Kpi
          label="Success rate"
          value={successLabel(succeeded, finished.length)}
          sub={
            finished.length === 0 ? 'No finished runs yet' : `Of ${finished.length} finished runs`
          }
        />
        <Kpi
          label="Agent time · 24h"
          value={totalMs === 0 ? DASH : formatDuration(totalMs)}
          sub={median === null ? 'No finished runs yet' : `Median run ${formatSince(median)}`}
        />
        <Kpi
          label="Spend · 24h"
          value={formatCost(cost.usd, cost.priced > 0)}
          sub={
            runs.length === 0
              ? 'No runs'
              : cost.unpriced > 0
                ? `Excludes ${cost.unpriced} unpriced ${cost.unpriced === 1 ? 'run' : 'runs'}`
                : 'All runs priced'
          }
        />
      </div>

      <div className="cluster stretch">
        <div style={{ flex: '2 1 520px', minWidth: 0 }}>
          <Panel
            className="github-live-throughput"
            title="Throughput"
            right={
              <span className="cluster stretch text-sm text-soft">
                {roles.map((role) => (
                  <span className="cluster gap-xs" key={role}>
                    <span
                      aria-hidden="true"
                      style={{
                        width: 8,
                        height: 8,
                        borderRadius: 2,
                        background: roleColor(role),
                        display: 'inline-block',
                      }}
                    />
                    {roleLabel(role)}
                  </span>
                ))}
              </span>
            }
          >
            <p style={{ margin: '0 0 12px', fontSize: 12, color: 'var(--ink-3)' }}>
              Runs started per hour, by role · {bins.reduce((total, bin) => total + bin.total, 0)}{' '}
              runs in 24h
            </p>
            <Throughput bins={bins} roles={roles} />
          </Panel>
        </div>
        <div style={{ flex: '1 1 300px', minWidth: 0 }}>
          <Panel
            className="github-live-split"
            title="Agent time by role"
            right={<span className="text-sm text-muted">{formatDuration(splitTotal)} · 24h</span>}
          >
            {splitTotal === 0 ? (
              <p className="github-live-queue-empty text-muted">
                No finished run time in the last 24 hours.
              </p>
            ) : (
              <div className="stack">
                {split.map((part) => {
                  const pct = Math.round((part.ms / splitTotal) * 100)
                  return (
                    <div className="stack gap-xs" key={part.role}>
                      <div className="cluster gap-sm between stretch text-sm">
                        <span className="cluster gap-sm text-strong">
                          <span
                            aria-hidden="true"
                            style={{
                              width: 8,
                              height: 8,
                              borderRadius: 2,
                              background: roleColor(part.role),
                              display: 'inline-block',
                            }}
                          />
                          {roleLabel(part.role)}
                        </span>
                        <span style={{ color: 'var(--ink-2)', fontVariantNumeric: 'tabular-nums' }}>
                          {formatDuration(part.ms)} · {pct}%
                        </span>
                      </div>
                      <div
                        style={{
                          height: 8,
                          background: 'var(--paper-2)',
                          borderRadius: 4,
                          overflow: 'hidden',
                        }}
                      >
                        <div
                          style={{
                            height: 8,
                            width: `${pct}%`,
                            background: roleColor(part.role),
                            borderRadius: 4,
                          }}
                        />
                      </div>
                    </div>
                  )
                })}
              </div>
            )}
            <div
              style={{
                marginTop: 'auto',
                paddingTop: 12,
                borderTop: '1px solid var(--rule-soft)',
                display: 'flex',
                justifyContent: 'space-between',
                fontSize: 13,
              }}
            >
              <span className="text-soft">Spend · 24h</span>
              <span style={{ fontWeight: 600, fontVariantNumeric: 'tabular-nums' }}>
                {formatCost(cost.usd, cost.priced > 0)}
              </span>
            </div>
          </Panel>
        </div>
      </div>

      <Panel
        className="github-live-agents"
        title="Agent fleet"
        right={<span className="text-sm text-muted">Most recently active first</span>}
      >
        <div style={{ overflowX: 'auto' }}>
          <div style={{ minWidth: 1040 }}>
            <RegisterTable
              rows={agents}
              columns={agentColumns}
              rowKey={(row: AgentRow) => row.agent}
              emptyLabel="No agent activity in the last 24 hours"
              withRowNumbers={false}
            />
          </div>
        </div>
      </Panel>

      <Panel className="github-live-queue-panel" title="Run queue">
        <Tabs
          aria-label="Run queue"
          value={tab}
          onChange={(next: string) => setTab(next as QueueTab)}
          tabs={[
            { value: 'running', label: `Running (${running.length})` },
            { value: 'queued', label: `Queued (${queued.length})` },
            {
              value: 'finished',
              label: `Recently finished (${Math.min(finished.length, RECENT_LIMIT)})`,
            },
          ]}
        />
        <div style={{ overflowX: 'auto', marginTop: 12 }}>
          <div style={{ minWidth: 960 }}>
            <RegisterTable
              rows={queueRows}
              columns={queueColumns}
              rowKey={(run: Run) => run.id}
              emptyLabel={queueEmpty[tab]}
              withRowNumbers={false}
            />
          </div>
        </div>
      </Panel>
    </div>
  )
}
