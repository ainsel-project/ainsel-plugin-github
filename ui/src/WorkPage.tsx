import {
  Button,
  Field,
  Input,
  Notice,
  Panel,
  RegisterTable,
  Select,
  Tabs,
  usePluginContext,
} from '@ainsel/plugin-sdk'
import { useEffect, useState } from 'react'
import type { CSSProperties, MouseEvent } from 'react'
import type { Item, Repo, WorkResponse } from './api'
import { DASH, formatCost, formatDuration, formatRelative } from './format'
import { WorkItemDetail } from './WorkItemDetail'
import { ICON_BUTTON_STYLE, MONO_STYLE, STAGE_COLOR, StatusPill } from './WorkStatus'
import {
  allRuns,
  handoff,
  handoffLabel,
  inView,
  matchesFilters,
  newestRun,
  repoOptions,
  roleOptions,
  STAGE_WORD,
  statusOf,
  threadKey,
  threadTotals,
  toCsv,
  totalsOf,
  type Filters,
  type Row,
  type View,
} from './workThreads'

// WorkPage is the manifest's page "/work" ("Issues & PRs"), named there by
// `ui.pages[1].component`. It is one flat row per thread — an issue or pull request the
// agents worked on — with the pulls linked under it, the hand-off the work has reached,
// its runs, its time, its cost and when it last moved, in the console's RegisterTable.
// The nesting the backend reports in `item.prs` stays inside the row, in the Linked PRs
// cell, rather than as DOM depth: an admin scanning for what to look at next reads down
// the columns, and a table sorts and scans where nested blocks do neither.
//
// The api client the console hands over is already bound to this plugin's mount, so the
// call is "/work" — the page never spells the plugin id into a path. Only what the backend
// returned is shown: every URL comes from the plugin, which builds it from the install's
// target (github.com or the GHES host), so a GHES install links to its own host without
// anything here knowing it — and an install with no web address to build from gets plain
// text, not a link to nowhere (docs/work-view.md).
//
// The page fetches once per period. Everything else — the tabs, the search, the selects,
// the paging and the side panel — is a view over that one payload, so a filter never costs
// a request and the summary strip always counts the same rows the table draws from.

// The periods /work accepts as `since`: a whole number of days, or the 24 hours the Live
// page also reads. The backend's own default is 30 days, so the page asks for that by name
// rather than sending nothing.
const PERIODS = [
  { value: '1d', label: 'Last 24 hours' },
  { value: '7d', label: 'Last 7 days' },
  { value: '30d', label: 'Last 30 days' },
]
const DEFAULT_PERIOD = '30d'

// Rows per page. The page is a slice of the sorted list the one fetch holds, so changing
// the page size or the page is a re-slice, never another request.
const PAGE_SIZES = [25, 50, 100]
const DEFAULT_PAGE_SIZE = 25

const VIEWS: { value: View; label: string }[] = [
  { value: 'all', label: 'All' },
  { value: 'progress', label: 'In progress' },
  { value: 'attention', label: 'Needs attention' },
  { value: 'done', label: 'Done' },
]

const CSV_FILENAME = 'github-work-threads.csv'

// The table's row states. RegisterTable draws its rows with no class of the page's own and no
// handler, so the pointer, the hover tint, the selected row's tint and the focus ring are
// written here, scoped to the table's wrapper. The bundle ships no stylesheet, so this is the
// one place a rule is written out, and only for states a style prop cannot reach.
const WORK_CSS = `
.github-work-table tbody tr { cursor: pointer; }
.github-work-table tbody tr:hover td { background: var(--hover-subtle); }
.github-work-table tbody tr.github-row-selected td { background: var(--signal-haze); }
.github-work-open:focus-visible, .github-work-icon:focus-visible, .github-work-page-button:focus-visible { outline: 2px solid var(--signal); outline-offset: 1px; }
`

// `now` is sampled once per render, in the page, and threaded in here — two rows
// straddling a minute boundary must not disagree with each other about what "now" is.
// There is no ticking timer: the page fetches once, and "when did this last move" is
// what the column is for.
const columnsFor = (now: Date, openThread: (item: Item) => void) => [
  {
    key: 'thread',
    header: 'Thread',
    cell: (row: Row) => {
      const { item } = row
      const number = item.subject.number
      // The payload carries this plugin's kind slug ("issue" / "pull" — GitHub's vocabulary,
      // not Forgejo's "pulls"); the table shows the word an operator uses.
      const isPull = item.subject.kind === 'pull'
      const title = item.subject.title ?? ''
      return (
        <div className="cluster gap-sm top">
          <KindIcon pull={isPull} />
          <div
            style={{
              display: 'flex',
              flexDirection: 'column',
              gap: 2,
              minWidth: 0,
              flex: '1 1 auto',
            }}
          >
            <button
              type="button"
              className="github-work-open"
              onClick={() => openThread(item)}
              style={TITLE_BUTTON_STYLE}
            >
              {title === '' ? `#${number}` : title}
            </button>
            <span className="text-sm text-muted">
              {row.repoUrl === '' ? (
                <span>{item.subject.repo}</span>
              ) : (
                <a
                  href={row.repoUrl}
                  target="_blank"
                  rel="noreferrer"
                  className="github-repo-link"
                  style={{ color: 'inherit' }}
                >
                  {item.subject.repo}
                </a>
              )}{' '}
              <span style={MONO_STYLE}>#{number}</span>
            </span>
          </div>
          {/* An install with no web address (an enterprise target with an empty host) leaves
              every URL empty; the thread then has no external link to offer, and the title
              still opens the panel (docs/work-view.md). */}
          {item.url !== '' && (
            <a
              href={item.url}
              target="_blank"
              rel="noreferrer"
              aria-label={`Open ${isPull ? 'pull request' : 'issue'} #${number} on GitHub`}
              title="Open on GitHub"
              className="github-work-icon"
              style={EXTERNAL_LINK_STYLE}
            >
              ↗
            </a>
          )}
        </div>
      )
    },
  },
  {
    key: 'handoff',
    header: 'Hand-off',
    width: 150,
    cell: (row: Row) => {
      const hand = handoff(row.item)
      return (
        <div className="stack gap-xs">
          <span
            role="img"
            aria-label={hand
              .map((segment) => `${segment.name} ${STAGE_WORD[segment.stage]}`)
              .join(', ')}
            style={{ display: 'flex', gap: 3 }}
          >
            {hand.map((segment) => (
              <span
                key={segment.role}
                style={{
                  width: 26,
                  height: 6,
                  borderRadius: 3,
                  background: STAGE_COLOR[segment.stage],
                }}
              />
            ))}
          </span>
          <span className="text-sm text-soft">{handoffLabel(hand)}</span>
        </div>
      )
    },
  },
  {
    key: 'prs',
    header: 'Linked PRs',
    width: 110,
    cell: (row: Row) =>
      row.item.prs.length === 0
        ? DASH
        : row.item.prs.map((pr, index) => (
            <span key={threadKey(pr.subject)} className="github-nested-pr">
              {index > 0 ? ', ' : ''}
              {pr.url === '' ? (
                `#${pr.subject.number}`
              ) : (
                <a
                  href={pr.url}
                  target="_blank"
                  rel="noreferrer"
                  className="github-pr-link"
                  style={{ ...MONO_STYLE, color: 'var(--signal)' }}
                >
                  #{pr.subject.number}
                </a>
              )}
            </span>
          )),
  },
  {
    key: 'status',
    header: 'Status',
    width: 120,
    cell: (row: Row) => {
      const status = statusOf(newestRun(allRuns(row.item)))
      return <StatusPill label={status.label} tone={status.tone} />
    },
  },
  {
    key: 'runs',
    header: 'Runs',
    width: 64,
    align: 'right' as const,
    cell: (row: Row) => String(allRuns(row.item).length),
  },
  {
    key: 'time',
    header: 'Agent time',
    width: 96,
    align: 'right' as const,
    // The thread's time: the item's own plus each nested pull request's, so the reviewer that
    // ran on the pull request shows up in the row that links it.
    cell: (row: Row) => formatDuration(threadTotals(row.item).durationMs),
  },
  {
    key: 'cost',
    header: 'Cost',
    width: 84,
    align: 'right' as const,
    // The thread's cost: one run the hub could not price anywhere on the thread makes the row
    // unknown rather than partly priced, and a thread nobody ran has nothing to price at all.
    cell: (row: Row) => {
      const totals = threadTotals(row.item)
      return formatCost(totals.costUsd, totals.costKnown)
    },
  },
  {
    key: 'updated',
    header: 'Updated ↓',
    width: 110,
    cell: (row: Row) => (
      <span className="text-soft" title={new Date(row.item.lastActivity).toLocaleString()}>
        {formatRelative(row.item.lastActivity, now)}
      </span>
    ),
  },
]

export function WorkPage() {
  const { api } = usePluginContext()
  const [repos, setRepos] = useState<Repo[]>([])
  const [period, setPeriod] = useState(DEFAULT_PERIOD)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  // The empty answer's reason: the plugin only observes, so an empty table is
  // often an empty list of observed groups — the answer says so, and the page
  // shows it with the way to change it rather than a bare zero.
  const [reason, setReason] = useState<string | null>(null)
  const [filters, setFilters] = useState<Filters>({ view: 'all', query: '', repo: '', role: '' })
  const [pageSize, setPageSize] = useState(DEFAULT_PAGE_SIZE)
  const [page, setPage] = useState(1)
  const [selectedKey, setSelectedKey] = useState<string | null>(null)

  useEffect(() => {
    // A response for a period the admin has since moved off must not overwrite the one they
    // are looking at now, so a stale answer is dropped rather than shown.
    let current = true
    setLoading(true)
    setError(null)
    setReason(null)
    api
      .get('/work', { query: { since: period } })
      .then((response) => {
        if (!current) return
        const answer = response as WorkResponse
        setRepos(answer.repos)
        setReason(answer.reason ?? null)
      })
      .catch((err) => {
        if (current) setError(err.message)
      })
      .finally(() => {
        if (current) setLoading(false)
      })
    return () => {
      current = false
    }
  }, [api, period])

  // Every filter change returns to the first page: the page a filter was on may not exist under
  // the filter's new rows.
  function updateFilters(next: Partial<Filters>) {
    setFilters((current) => ({ ...current, ...next }))
    setPage(1)
  }

  function openThread(item: Item) {
    setSelectedKey(threadKey(item.subject))
  }

  const now = new Date()
  const rows = flatten(repos)
  const filtered = rows.filter((row) => matchesFilters(row, filters))

  // The page index is clamped rather than trusted: it is state held across a re-render, and
  // nothing stops it from naming a page the current rows do not have — a first render at a
  // high index, or a future caller that resets the rows under it. An out-of-range index would
  // draw an empty table over a footer that says there are rows.
  const pageCount = Math.max(1, Math.ceil(filtered.length / pageSize))
  const currentPage = Math.min(Math.max(1, page), pageCount)
  const first = (currentPage - 1) * pageSize
  const pageRows = filtered.slice(first, first + pageSize)

  // The totals and the tab counts come from every row, not the filtered ones: the summary
  // strip describes the period, and the tabs say how many threads each view would show.
  const totals = totalsOf(rows)
  const counts = Object.fromEntries(
    VIEWS.map((view) => [view.value, rows.filter((row) => inView(row.item, view.value)).length]),
  ) as Record<View, number>

  const selection = selectedKey === null ? null : findThread(rows, selectedKey)
  const columns = columnsFor(now, openThread)

  // RegisterTable takes no row handlers, so a click on the table's body is read here: a click
  // on a link or a title button does its own work, and a click anywhere else on a row opens
  // that row. The keyboard path is the title button itself.
  function onTableClick(event: MouseEvent<HTMLDivElement>) {
    const target = event.target as Element
    if (target.closest('a, button') !== null) return
    const tr = target.closest('tbody tr')
    if (tr === null || tr.parentElement === null) return
    const row = pageRows[Array.from(tr.parentElement.children).indexOf(tr)]
    if (row !== undefined) openThread(row.item)
  }

  return (
    <div className="stack gap-lg">
      <style>{WORK_CSS}</style>

      <div
        style={{
          display: 'flex',
          flexWrap: 'wrap',
          alignItems: 'flex-end',
          justifyContent: 'space-between',
          gap: 16,
        }}
      >
        <p style={{ margin: 0, fontSize: 14, color: 'var(--ink-2)' }}>
          Every thread the agents touched, its hand-off stage, and what it cost.
        </p>
        <div style={{ display: 'flex', flexWrap: 'wrap', alignItems: 'flex-end', gap: 10 }}>
          <Field htmlFor="github-work-period" label="Period">
            <Select
              id="github-work-period"
              value={period}
              onChange={(next: string) => {
                setPeriod(next)
                setPage(1)
              }}
              options={PERIODS}
            />
          </Field>
          <Button onClick={() => downloadCsv(filtered)} disabled={filtered.length === 0}>
            Export CSV
          </Button>
        </div>
      </div>

      {loading && <p className="github-status">Loading...</p>}
      {!loading && error && <p className="github-error">Could not reach work API</p>}

      {!loading && !error && reason !== null && (
        <Notice variant="info">
          <span>{reason}</span>{' '}
          <a className="github-work-settings" href="settings">
            Settings
          </a>
        </Notice>
      )}

      {!loading && !error && (
        <>
          <Panel>
            <div className="cluster gap-xs stretch">
              <SummaryStat label="Threads" value={String(totals.threads)} />
              <SummaryStat label="Repositories" value={String(totals.repos)} />
              <SummaryStat label="In progress" value={String(totals.inProgress)} />
              <SummaryStat label="Agent time" value={formatDuration(totals.agentMs)} />
              <SummaryStat
                label="Spend"
                value={formatCost(totals.spendUsd, totals.spendKnown)}
                note={totals.spendKnown ? undefined : 'Some runs have no measured cost'}
              />
            </div>
          </Panel>

          <div className="cluster top">
            <div style={{ flex: '999 1 640px', minWidth: 0 }}>
              <Panel>
                <Tabs
                  aria-label="Views"
                  value={filters.view}
                  onChange={(next: string) => updateFilters({ view: next as View })}
                  tabs={VIEWS.map((view) => ({
                    value: view.value,
                    label: `${view.label} (${counts[view.value]})`,
                  }))}
                />

                <div
                  style={{
                    display: 'flex',
                    flexWrap: 'wrap',
                    gap: 10,
                    alignItems: 'flex-end',
                    padding: '12px 20px',
                  }}
                >
                  <div style={{ flex: '1 1 240px', minWidth: 0 }}>
                    <Field htmlFor="github-work-search" label="Search threads">
                      <Input
                        id="github-work-search"
                        type="search"
                        placeholder="Title or number"
                        value={filters.query}
                        onChange={(event: { target: { value: string } }) =>
                          updateFilters({ query: event.target.value })
                        }
                      />
                    </Field>
                  </div>
                  <Field htmlFor="github-work-repo" label="Repository">
                    <Select
                      id="github-work-repo"
                      value={filters.repo}
                      onChange={(next: string) => updateFilters({ repo: next })}
                      options={[
                        { value: '', label: 'All repositories' },
                        ...repoOptions(rows).map((repo) => ({ value: repo, label: repo })),
                      ]}
                    />
                  </Field>
                  <Field htmlFor="github-work-role" label="Role">
                    <Select
                      id="github-work-role"
                      value={filters.role}
                      onChange={(next: string) => updateFilters({ role: next })}
                      options={[
                        { value: '', label: 'Any role' },
                        ...roleOptions(rows).map((role) => ({
                          value: role,
                          label: capitalise(role),
                        })),
                      ]}
                    />
                  </Field>
                </div>

                <div
                  className="github-work-table"
                  onClick={onTableClick}
                  style={{ overflowX: 'auto' }}
                >
                  <RegisterTable
                    rows={pageRows}
                    columns={columns}
                    rowKey={(row: Row) => threadKey(row.item.subject)}
                    rowClassName={(row: Row) =>
                      threadKey(row.item.subject) === selectedKey
                        ? 'github-row-selected'
                        : undefined
                    }
                    withRowNumbers={false}
                    emptyLabel={
                      rows.length === 0
                        ? 'No issues or pull requests worked on yet'
                        : 'No threads match this view.'
                    }
                  />
                </div>

                {filtered.length > 0 && (
                  <div
                    style={{
                      display: 'flex',
                      flexWrap: 'wrap',
                      justifyContent: 'space-between',
                      alignItems: 'center',
                      gap: 10,
                      padding: '12px 20px',
                      borderTop: '1px solid var(--rule-soft)',
                      fontSize: 13,
                      color: 'var(--ink-2)',
                    }}
                  >
                    <span>
                      Showing {first + 1}–{Math.min(first + pageSize, filtered.length)} of{' '}
                      {filtered.length} threads
                    </span>
                    <div style={{ display: 'flex', alignItems: 'flex-end', gap: 8 }}>
                      <Field htmlFor="github-work-page-size" label="Rows per page">
                        <Select
                          id="github-work-page-size"
                          size="sm"
                          value={String(pageSize)}
                          onChange={(next: string) => {
                            setPageSize(Number(next))
                            setPage(1)
                          }}
                          options={PAGE_SIZES.map((size) => ({
                            value: String(size),
                            label: String(size),
                          }))}
                        />
                      </Field>
                      <PagerButton
                        label="Previous page"
                        disabled={currentPage <= 1}
                        onClick={() => setPage(currentPage - 1)}
                        chevron="left"
                      />
                      <PagerButton
                        label="Next page"
                        disabled={currentPage >= pageCount}
                        onClick={() => setPage(currentPage + 1)}
                        chevron="right"
                      />
                    </div>
                  </div>
                )}
              </Panel>
            </div>

            {selection !== null && (
              <div style={{ flex: '1 1 360px', maxWidth: 460, minWidth: 0 }}>
                <WorkItemDetail
                  item={selection.item}
                  linkedIssue={selection.parent}
                  now={now}
                  onOpen={openThread}
                  onClose={() => setSelectedKey(null)}
                />
              </div>
            )}
          </div>
        </>
      )}
    </div>
  )
}

// The flattened threads, newest activity first. The response sorts within a repo, but a quiet
// repo may hold an item older than a busy one's, and the admin scanning for what to look at next
// reads down this column. The sort is over the locally built array only — the payload state is
// never mutated.
function flatten(repos: Repo[]): Row[] {
  const rows: Row[] = []
  for (const repo of repos) {
    for (const item of repo.items) {
      rows.push({ item, repoUrl: repo.url })
    }
  }
  return rows.sort(
    (a, b) => new Date(b.item.lastActivity).getTime() - new Date(a.item.lastActivity).getTime(),
  )
}

// findThread finds the thread a panel is open on, whether it is a top-level row or a pull
// request nested under one. A pull opened from its issue reports that issue as its parent, so
// the panel can link back to it.
function findThread(rows: Row[], key: string): { item: Item; parent: Item | null } | null {
  for (const row of rows) {
    if (threadKey(row.item.subject) === key) return { item: row.item, parent: null }
    for (const pr of row.item.prs) {
      if (threadKey(pr.subject) === key) return { item: pr, parent: row.item }
    }
  }
  return null
}

// downloadCsv hands the browser the filtered threads as a file. The object URL is revoked on
// the next tick rather than at once: revoking it in the same turn can cancel the save in some
// browsers.
function downloadCsv(rows: Row[]) {
  const url = URL.createObjectURL(new Blob([toCsv(rows)], { type: 'text/csv;charset=utf-8' }))
  const link = document.createElement('a')
  link.href = url
  link.download = CSV_FILENAME
  document.body.append(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 0)
}

function SummaryStat({ label, value, note }: { label: string; value: string; note?: string }) {
  return (
    <div
      style={{
        flex: '1 1 160px',
        minWidth: 0,
        padding: '14px 20px',
        borderRight: '1px solid var(--rule-soft)',
        display: 'flex',
        flexDirection: 'column',
        gap: 2,
      }}
    >
      <span className="text-sm text-soft text-strong">{label}</span>
      <span
        style={{
          fontSize: 20,
          fontWeight: 600,
          color: 'var(--ink)',
          fontVariantNumeric: 'tabular-nums',
        }}
      >
        {value}
      </span>
      {note !== undefined && <span className="text-sm text-muted">{note}</span>}
    </div>
  )
}

// PagerButton is an icon-only Previous or Next. It is a real button, named by its label, and
// dimmed while disabled so the bound it sits at reads as a bound rather than as broken.
function PagerButton({
  label,
  disabled,
  onClick,
  chevron,
}: {
  label: string
  disabled: boolean
  onClick: () => void
  chevron: 'left' | 'right'
}) {
  return (
    <button
      type="button"
      aria-label={label}
      disabled={disabled}
      onClick={onClick}
      className="github-work-page-button"
      style={{
        ...ICON_BUTTON_STYLE,
        opacity: disabled ? 0.5 : 1,
        cursor: disabled ? 'default' : 'pointer',
      }}
    >
      <svg
        width="14"
        height="14"
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
        aria-hidden="true"
      >
        <path d={chevron === 'left' ? 'M15 18l-6-6 6-6' : 'M9 18l6-6-6-6'} />
      </svg>
    </button>
  )
}

// KindIcon marks a thread as an issue or a pull request at a glance, with a name the screen
// reader hears. The two shapes are the ones GitHub draws for each.
function KindIcon({ pull }: { pull: boolean }) {
  const label = pull ? 'Pull request' : 'Issue'
  const color = pull ? 'var(--signal-ink)' : 'var(--ok)'
  return (
    <svg
      width="16"
      height="16"
      viewBox="0 0 24 24"
      fill="none"
      stroke={color}
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      role="img"
      aria-label={label}
      style={{ flex: '0 0 auto', marginTop: 1 }}
    >
      {pull ? (
        <>
          <circle cx="18" cy="18" r="3" />
          <circle cx="6" cy="6" r="3" />
          <path d="M13 6h3a2 2 0 0 1 2 2v7" />
          <path d="M6 9v12" />
        </>
      ) : (
        <>
          <circle cx="12" cy="12" r="9" />
          <circle cx="12" cy="12" r="1.5" fill={color} />
        </>
      )}
    </svg>
  )
}

function capitalise(role: string): string {
  return role.charAt(0).toUpperCase() + role.slice(1)
}

const TITLE_BUTTON_STYLE: CSSProperties = {
  border: 0,
  padding: 0,
  background: 'transparent',
  textAlign: 'left',
  font: 'inherit',
  fontSize: 13,
  fontWeight: 500,
  color: 'var(--ink)',
  cursor: 'pointer',
  maxWidth: '100%',
  overflow: 'hidden',
  textOverflow: 'ellipsis',
  whiteSpace: 'nowrap',
}

const EXTERNAL_LINK_STYLE: CSSProperties = {
  flex: '0 0 auto',
  color: 'var(--ink-3)',
  fontSize: 14,
  lineHeight: '18px',
  textDecoration: 'none',
}
