import { Panel } from '@ainsel/plugin-sdk'
import type { CSSProperties } from 'react'
import type { Item, Run } from './api'
import { DASH, formatCost, formatDuration, formatRelative } from './format'
import { ICON_BUTTON_STYLE, MONO_STYLE, StatusPill } from './WorkStatus'
import { allRuns, newestRun, statusOf, threadKey, threadTotals } from './workThreads'

// WorkItemDetail is the side panel the Issues & PRs table opens beside itself when a row is
// picked. It answers "what did the agents do on this thread, and what did it cost" from
// the item the table already holds, so it costs no request: the /work payload carries every
// run a panel can show. Its numbers follow the table's: the cost, agent time and run count
// are the thread's totals — the item's own plus each nested pull request's, every run
// counted once — so the panel never disagrees with the row that opened it. The split stays
// visible: a line under the cards gives the item's own figures, and each nested pull still
// shows its own cost and time in the list below (docs/work-view.md).
//
// A pull request opened from its issue shows the issue it is linked to, and an issue shows
// its pull requests; each of them opens in this same panel, so the thread can be walked
// without leaving the table.

interface Props {
  item: Item
  // The issue a pull request is nested under, when the panel shows a pull request opened
  // from its issue. Null for an issue, and for a pull that references none.
  linkedIssue: Item | null
  now: Date
  onOpen: (item: Item) => void
  onClose: () => void
}

const KIND_WORD = (item: Item) => (item.subject.kind === 'pull' ? 'Pull request' : 'Issue')

// Each role gets a colour, and the same colour means the same thing wherever a run is drawn:
// the run's dot in this panel's list. The colours are console theme tokens behind plugin-level
// names, so the console's theme moves every hue and an operator can still re-point one role
// (`--live-developer: …`) without touching the bundle. A role the plugin does not know still
// draws, in the idle grey, rather than vanishing because nobody anticipated it.
const ROLE_COLORS: Record<string, string> = {
  refiner: 'var(--live-refiner, var(--warn))',
  developer: 'var(--live-developer, var(--signal))',
  reviewer: 'var(--live-reviewer, var(--stale))',
}

function roleColor(role: string): string {
  return ROLE_COLORS[role] ?? 'var(--ink-4)'
}

export function WorkItemDetail({ item, linkedIssue, now, onOpen, onClose }: Props) {
  const runs = allRuns(item)
  const newest = newestRun(runs)
  const status = statusOf(newest)
  const title = item.subject.title ?? ''
  const number = item.subject.number
  // The cards are the thread's totals, the same sums the row shows. `own` is the same
  // addition over the item alone, which is what the split line under the cards reports.
  const totals = threadTotals(item)
  const own = threadTotals({ ...item, prs: [] })

  return (
    <Panel>
      <div className="stack gap-xs" role="region" aria-label="Thread details">
        <div
          style={{
            padding: '16px 20px',
            borderBottom: '1px solid var(--rule-soft)',
            display: 'flex',
            flexDirection: 'column',
            gap: 8,
          }}
        >
          <div className="cluster gap-sm between">
            <span className="text-sm text-muted">
              {KIND_WORD(item)} · {item.subject.repo} <span style={MONO_STYLE}>#{number}</span>
            </span>
            <button
              type="button"
              aria-label="Close details"
              onClick={onClose}
              style={ICON_BUTTON_STYLE}
            >
              <svg
                width="14"
                height="14"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                strokeWidth="2"
                strokeLinecap="round"
                aria-hidden="true"
              >
                <path d="M18 6L6 18M6 6l12 12" />
              </svg>
            </button>
          </div>
          <h2
            style={{
              margin: 0,
              fontSize: 17,
              lineHeight: '24px',
              fontWeight: 600,
              color: 'var(--ink)',
            }}
          >
            {title === '' ? `#${number}` : title}
          </h2>
          <div className="cluster gap-sm">
            <StatusPill label={status.label} tone={status.tone} />
            {item.url !== '' && (
              <a href={item.url} target="_blank" rel="noreferrer" style={LINK}>
                Open on GitHub ↗
              </a>
            )}
          </div>
        </div>

        <div
          style={{
            padding: 16,
            display: 'grid',
            gridTemplateColumns: 'repeat(2, minmax(0, 1fr))',
            gap: 8,
          }}
        >
          <Stat label="Cost" value={formatCost(totals.costUsd, totals.costKnown)} />
          <Stat label="Agent time" value={formatDuration(totals.durationMs)} />
          <Stat label="Runs" value={String(totals.runs)} />
          <Stat
            label="Updated"
            value={formatRelative(item.lastActivity, now)}
            title={new Date(item.lastActivity).toLocaleString()}
          />
        </div>

        {item.prs.length > 0 && (
          // The cards add the thread up, so this line keeps the split readable: the issue's own
          // figures, then each nested pull request's, in the order the list below shows them.
          <div
            className="github-detail-split"
            style={{
              display: 'flex',
              flexWrap: 'wrap',
              gap: '2px 12px',
              padding: '0 20px 12px',
              fontSize: 12,
              color: 'var(--ink-3)',
            }}
          >
            <span>
              {`Thread totals include ${item.prs.length} linked ${item.prs.length === 1 ? 'pull request' : 'pull requests'}`}
            </span>
            <span>
              {`This ${KIND_WORD(item).toLowerCase()}: ${formatCost(own.costUsd, own.costKnown)} · ${own.runs} ${own.runs === 1 ? 'run' : 'runs'} · ${formatDuration(own.durationMs)}`}
            </span>
            {item.prs.map((pr) => (
              <span key={threadKey(pr.subject)}>
                {`#${pr.subject.number}: ${formatCost(pr.costUsd, pr.costKnown)} · ${pr.runs.length} ${pr.runs.length === 1 ? 'run' : 'runs'} · ${formatDuration(pr.durationMs)}`}
              </span>
            ))}
          </div>
        )}

        <div style={{ padding: '4px 20px 16px' }}>
          <h3 style={HEADING}>Run history</h3>
          {runs.length === 0 ? (
            <p style={{ margin: 0, fontSize: 13, color: 'var(--ink-3)' }}>
              No runs on this thread yet.
            </p>
          ) : (
            <ol
              style={{
                listStyle: 'none',
                margin: 0,
                padding: 0,
                display: 'flex',
                flexDirection: 'column',
              }}
            >
              {newestFirst(runs).map((run, index, all) => (
                <RunEntry
                  key={run.id}
                  run={run}
                  threadNumber={number}
                  last={index === all.length - 1}
                  now={now}
                />
              ))}
            </ol>
          )}
        </div>

        {item.prs.length > 0 && (
          <div
            style={{
              padding: '16px 20px',
              borderTop: '1px solid var(--rule-soft)',
              display: 'flex',
              flexDirection: 'column',
              gap: 8,
            }}
          >
            <h3 style={HEADING}>Linked pull requests</h3>
            {item.prs.map((pr) => (
              <ThreadButton key={threadKey(pr.subject)} thread={pr} onOpen={onOpen} />
            ))}
          </div>
        )}

        {linkedIssue !== null && (
          <div
            style={{
              padding: '16px 20px',
              borderTop: '1px solid var(--rule-soft)',
              display: 'flex',
              flexDirection: 'column',
              gap: 8,
            }}
          >
            <h3 style={HEADING}>Linked issue</h3>
            <ThreadButton thread={linkedIssue} onOpen={onOpen} />
          </div>
        )}
      </div>
    </Panel>
  )
}

// A run as one step of the history: its role's dot on a rail, then the role, the status,
// who ran it, when, for how long, what it cost, and its id. A run on a linked pull request
// names that pull's number, since the history mixes an issue's runs with its pulls'.
function RunEntry({
  run,
  threadNumber,
  last,
  now,
}: {
  run: Run
  threadNumber: number
  last: boolean
  now: Date
}) {
  const status = statusOf(run)
  const duration =
    run.durationMs !== undefined
      ? formatDuration(run.durationMs)
      : run.status === 'queued'
        ? 'not started'
        : DASH
  const onAnotherThread = run.subject.number !== threadNumber
  return (
    <li className="cluster gap-sm stretch">
      <div
        style={{ display: 'flex', flexDirection: 'column', alignItems: 'center', flex: '0 0 auto' }}
      >
        <span
          style={{
            width: 10,
            height: 10,
            borderRadius: 5,
            marginTop: 4,
            background: roleColor(run.role),
          }}
          aria-hidden="true"
        />
        {!last && (
          <span
            style={{ flex: '1 1 auto', width: 2, background: 'var(--rule-soft)', margin: '4px 0' }}
          />
        )}
      </div>
      <div
        style={{
          flex: '1 1 auto',
          minWidth: 0,
          paddingBottom: 14,
          display: 'flex',
          flexDirection: 'column',
          gap: 2,
        }}
      >
        <div className="cluster gap-sm between text-sm">
          <span style={{ fontWeight: 600, textTransform: 'capitalize' }}>{run.role}</span>
          <StatusPill label={status.label} tone={status.tone} />
        </div>
        <span className="text-sm text-muted">
          {run.agent} · {formatRelative(run.start, now)} · {duration} ·{' '}
          {formatCost(run.costUsd, run.costKnown)}
        </span>
        <span style={{ ...MONO_STYLE, fontSize: 11, color: 'var(--ink-3)' }}>
          {onAnotherThread && `#${run.subject.number} · `}
          {run.id}
        </span>
      </div>
    </li>
  )
}

// A thread named as a button that opens it in this panel. The number leads, so a list of
// pull requests scans down the column the way the table does.
function ThreadButton({ thread, onOpen }: { thread: Item; onOpen: (item: Item) => void }) {
  const status = statusOf(newestRun(allRuns(thread)))
  return (
    <button type="button" onClick={() => onOpen(thread)} style={THREAD_BUTTON}>
      <span>
        <span style={{ ...MONO_STYLE, color: 'var(--signal)' }}>#{thread.subject.number}</span>{' '}
        <span className="text-soft">{thread.subject.title ?? ''}</span>
      </span>
      <StatusPill label={status.label} tone={status.tone} />
    </button>
  )
}

function Stat({ label, value, title }: { label: string; value: string; title?: string }) {
  return (
    <div
      style={{
        display: 'flex',
        flexDirection: 'column',
        gap: 2,
        padding: 12,
        border: '1px solid var(--rule-soft)',
        borderRadius: 'var(--radius-sm)',
      }}
    >
      <span className="text-sm text-soft">{label}</span>
      <span
        title={title}
        style={{
          fontSize: 16,
          fontWeight: 600,
          color: 'var(--ink)',
          fontVariantNumeric: 'tabular-nums',
        }}
      >
        {value}
      </span>
    </div>
  )
}

// newestFirst orders the history by when each run started, latest on top: the run the
// thread is in now is the first thing an operator reads.
function newestFirst(runs: Run[]): Run[] {
  return [...runs].sort((a, b) => new Date(b.start).getTime() - new Date(a.start).getTime())
}

const HEADING: CSSProperties = { margin: 0, fontSize: 13, fontWeight: 600, color: 'var(--ink-2)' }

const LINK: CSSProperties = { fontSize: 13, fontWeight: 500, color: 'var(--signal)' }

const THREAD_BUTTON: CSSProperties = {
  display: 'flex',
  justifyContent: 'space-between',
  alignItems: 'center',
  gap: 8,
  padding: '10px 12px',
  border: '1px solid var(--rule-soft)',
  borderRadius: 'var(--radius-sm)',
  background: 'var(--paper)',
  color: 'var(--ink)',
  fontSize: 13,
  textAlign: 'left',
  cursor: 'pointer',
  width: '100%',
  minWidth: 0,
}
