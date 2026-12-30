/** @vitest-environment jsdom */
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { WorkPage } from './WorkPage'
import { get, isAllowedClass, pluginApiPath, PluginTestProvider } from './testing/sdk'
import type { Item, Repo, Run, WorkResponse } from './api'

// The console wraps every page in the plugin context; the mock answers for it
// and refuses to fill one without a provider, so every render goes through
// this helper.
function renderPage() {
  return render(
    <PluginTestProvider>
      <WorkPage />
    </PluginTestProvider>,
  )
}

const BASE = 'https://github.com'

// A lastActivity a fixed distance in the past, so the relative column can be
// asserted without racing the clock: `ago(5 * 60_000)` reads `5 min ago`
// however long the test suite has been running.
function ago(ms: number): string {
  return new Date(Date.now() - ms).toISOString()
}

// item is one thread the agents worked on. The cost fields are the interesting
// ones, since a cost nobody measured must not render as $0 (ruling C6); the
// URL matters too, since an install with no web address gets plain text.
function item(overrides: Partial<Item> = {}): Item {
  return {
    subject: { repo: 'o/r', number: 264, kind: 'issue', title: 'Fix something' },
    url: `${BASE}/o/r/issues/264`,
    runs: [],
    durationMs: 0,
    costUsd: null,
    costKnown: false,
    lastActivity: '2026-10-22T00:00:00Z',
    prs: [],
    ...overrides,
  }
}

function repo(overrides: Partial<Repo> = {}): Repo {
  return {
    repo: 'o/r',
    url: `${BASE}/o/r`,
    items: [item()],
    costUsd: null,
    costKnown: false,
    ...overrides,
  }
}

let runSeq = 0

function run(overrides: Partial<Run> = {}): Run {
  runSeq += 1
  return {
    id: `r-${runSeq}`,
    agent: 'dev-bot',
    role: 'developer',
    status: 'success',
    connector: 'c-e01e6f36',
    start: ago(60_000),
    costUsd: null,
    costKnown: false,
    subject: { repo: 'o/r', number: 264, kind: 'issue', title: 'Fix something' },
    url: `${BASE}/o/r/issues/264`,
    ...overrides,
  }
}

function answers(body: WorkResponse) {
  get.mockResolvedValue(body)
}

// A page-sized set of distinct issues, newest activity first in the table: row 1 is a
// minute old, row 2 two minutes, and so on, so the sort is decided rather than left to
// payload order, and the repo#number rowKeys cannot collide.
function manyItems(count: number): Item[] {
  return Array.from({ length: count }, (_, i) =>
    item({
      subject: { repo: 'o/r', number: i + 1, kind: 'issue', title: `Issue ${i + 1}` },
      url: `${BASE}/o/r/issues/${i + 1}`,
      lastActivity: ago((i + 1) * 60_000),
    }),
  )
}

// The body rows of the table, header excluded.
async function bodyRows(): Promise<HTMLElement[]> {
  await screen.findByTestId('register-table')
  return Array.from(document.querySelectorAll('tbody tr')) as HTMLElement[]
}

// The value a summary stat shows: its label and its value are sibling spans. The strip is the
// first thing on the page, so a label the table also uses (Agent time) is read from the strip.
function stat(label: string): string | null {
  return screen.getAllByText(label)[0].nextElementSibling?.textContent ?? null
}

// The side panel, once a thread is open in it.
function detail(): HTMLElement {
  return screen.getByRole('region', { name: 'Thread details' })
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
  delete (URL as unknown as Record<string, unknown>).createObjectURL
  delete (URL as unknown as Record<string, unknown>).revokeObjectURL
})

beforeEach(() => {
  get.mockReset()
  // A fetch left anywhere in the page would go past the console's api client —
  // with no credential of the caller's own — so it has to fail loudly here.
  vi.stubGlobal(
    'fetch',
    vi.fn(() => {
      throw new Error('the page must call the SDK api client, not fetch')
    }),
  )
})

describe('WorkPage', () => {
  it('renders successfully', async () => {
    answers({ repos: [] })

    renderPage()

    expect(await screen.findByText('No issues or pull requests worked on yet')).toBeDefined()
  })

  it('asks its own backend for /work with the period, never a path with the plugin id in it', async () => {
    answers({ repos: [] })

    renderPage()
    await screen.findByText('No issues or pull requests worked on yet')

    // The console's client is bound to /api/v1/plugins/github/api, so the page asks for
    // the mount-relative path and the mount never appears. The period is the backend's
    // own `since` parameter, and the page asks for the 30-day default by name.
    expect(get).toHaveBeenCalledWith('/work', { query: { since: '30d' } })
    expect(pluginApiPath(get)).not.toContain('/api/v1/plugins/')
  })

  it('refetches for the period the admin picks, and goes back to page one', async () => {
    answers({ repos: [repo({ items: manyItems(30) })] })

    renderPage()
    await bodyRows()
    fireEvent.change(screen.getByLabelText('Rows per page'), { target: { value: '25' } })
    fireEvent.click(screen.getByRole('button', { name: 'Next page' }))
    expect(screen.getByText('Showing 26–30 of 30 threads')).toBeDefined()

    fireEvent.change(screen.getByLabelText('Period'), { target: { value: '1d' } })

    expect(get).toHaveBeenLastCalledWith('/work', { query: { since: '1d' } })
    await bodyRows()
    expect(screen.getByText('Showing 1–25 of 30 threads')).toBeDefined()
  })

  it('renders one row per thread with the hand-off, status, runs, time, cost and activity', async () => {
    const lastActivity = ago(5 * 60_000)
    answers({
      repos: [
        repo({
          items: [
            item({
              durationMs: 185_000,
              costUsd: 1.2,
              costKnown: true,
              lastActivity,
              runs: [
                run({ role: 'refiner', status: 'success' }),
                run({ role: 'developer', status: 'success' }),
              ],
            }),
          ],
        }),
      ],
    })

    renderPage()

    const [row] = await bodyRows()
    expect(within(row).getByRole('button', { name: 'Fix something' })).toBeDefined()
    expect(within(row).getByRole('img', { name: 'Issue' })).toBeDefined()

    // The repo and number sit under the title, muted, and the title opens the panel.
    expect(within(row).getByText('o/r')).toBeDefined()
    expect(within(row).getByText('#264')).toBeDefined()

    // Hand-off: refine and develop are done, review has no run yet.
    expect(
      within(row).getByRole('img', { name: 'Refine done, Develop done, Review not started' }),
    ).toBeDefined()
    expect(within(row).getByText('Develop · done')).toBeDefined()

    // The newest run succeeded, so the status reads Succeeded; the cost and time are the
    // item's own.
    expect(within(row).getByText('Succeeded')).toBeDefined()
    expect(within(row).getByText('2')).toBeDefined()
    expect(within(row).getByText('3m 05s')).toBeDefined()
    expect(within(row).getByText('$1.20')).toBeDefined()

    const last = within(row).getByText('5 min ago')
    expect(last.getAttribute('title')).toBe(new Date(lastActivity).toLocaleString())
  })

  it("adds a nested pull request's runs, time and cost to the row that links it", async () => {
    // A thread whose only reviewer run is on its pull request: the row still counts that run
    // and still bills for it, so review cost is not invisible on every row.
    answers({
      repos: [
        repo({
          items: [
            item({
              subject: { repo: 'o/r', number: 1, kind: 'issue' },
              durationMs: 60_000,
              costUsd: 0.04,
              costKnown: true,
              runs: [run({ status: 'success' })],
              prs: [
                item({
                  subject: { repo: 'o/r', number: 2, kind: 'pull' },
                  url: `${BASE}/o/r/pull/2`,
                  durationMs: 60_000,
                  costUsd: 0.04,
                  costKnown: true,
                  runs: [run({ role: 'reviewer', status: 'success' })],
                }),
              ],
            }),
          ],
        }),
      ],
    })

    renderPage()

    const [row] = await bodyRows()
    // The reviewer ran on the pull: its run, its minute and its 4 cents land in the issue's row.
    expect(within(row).getByText('2')).toBeDefined()
    expect(within(row).getByText('2m 00s')).toBeDefined()
    expect(within(row).getByText('$0.08')).toBeDefined()
  })

  it("leaves the row's cost unknown when a nested pull request has an unpriced run", async () => {
    // One run the hub could not price anywhere on the thread makes the whole row unknown,
    // rather than a sum that quietly leaves the unpriced run out.
    answers({
      repos: [
        repo({
          items: [
            item({
              subject: { repo: 'o/r', number: 1, kind: 'issue' },
              durationMs: 60_000,
              costUsd: 0.04,
              costKnown: true,
              runs: [run({ status: 'success' })],
              prs: [
                item({
                  subject: { repo: 'o/r', number: 2, kind: 'pull' },
                  url: `${BASE}/o/r/pull/2`,
                  durationMs: 60_000,
                  costUsd: null,
                  costKnown: false,
                  runs: [run({ role: 'reviewer', status: 'success' })],
                }),
              ],
            }),
          ],
        }),
      ],
    })

    renderPage()

    const [row] = await bodyRows()
    expect(within(row).getByText('—')).toBeDefined()
    // The run and time counts do not depend on the price.
    expect(within(row).getByText('2')).toBeDefined()
    expect(within(row).getByText('2m 00s')).toBeDefined()
  })

  it('opens the external link on GitHub in a new tab, named by what it opens', async () => {
    answers({ repos: [repo()] })

    renderPage()

    const [row] = await bodyRows()
    const external = within(row).getByRole('link', { name: 'Open issue #264 on GitHub' })
    expect(external.getAttribute('href')).toBe(`${BASE}/o/r/issues/264`)
    expect(external.getAttribute('target')).toBe('_blank')
  })

  it("labels a pull as PR, from this plugin's kind slug", async () => {
    answers({
      repos: [
        repo({
          items: [
            item({
              subject: { repo: 'o/r', number: 265, kind: 'pull', title: 'The fix' },
              url: `${BASE}/o/r/pull/265`,
            }),
          ],
        }),
      ],
    })

    renderPage()

    const [row] = await bodyRows()
    expect(within(row).getByRole('img', { name: 'Pull request' })).toBeDefined()
    expect(within(row).getByRole('button', { name: 'The fix' })).toBeDefined()
  })

  it('flattens rows across repos and sorts them newest activity first', async () => {
    // A quiet repo's old item must land below a busy repo's new one, even
    // though the payload lists the quiet repo first: the admin scans down the
    // Last activity column, not along the repos.
    answers({
      repos: [
        repo({
          repo: 'o/quiet',
          url: `${BASE}/o/quiet`,
          items: [
            item({
              subject: { repo: 'o/quiet', number: 1, kind: 'issue' },
              lastActivity: '2026-10-25T00:00:00Z',
            }),
          ],
        }),
        repo({
          repo: 'o/busy',
          url: `${BASE}/o/busy`,
          items: [
            item({
              subject: { repo: 'o/busy', number: 2, kind: 'issue' },
              lastActivity: '2026-10-27T00:00:00Z',
            }),
          ],
        }),
      ],
    })

    renderPage()

    const rows = await bodyRows()
    expect(rows).toHaveLength(2)
    expect(within(rows[0]).getByRole('link', { name: 'o/busy' })).toBeDefined()
    expect(within(rows[1]).getByRole('link', { name: 'o/quiet' })).toBeDefined()
  })

  it('shows the summary strip counted off every thread, with pulls nested in once', async () => {
    answers({
      repos: [
        repo({
          items: [
            item({
              subject: { repo: 'o/r', number: 1, kind: 'issue' },
              durationMs: 60_000,
              costUsd: 1.5,
              costKnown: true,
              runs: [run({ status: 'running' })],
              prs: [
                item({
                  subject: { repo: 'o/r', number: 2, kind: 'pull' },
                  durationMs: 120_000,
                  costUsd: 0.5,
                  costKnown: true,
                  runs: [run({ status: 'success' })],
                }),
              ],
            }),
            item({
              subject: { repo: 'o/r', number: 3, kind: 'issue' },
              durationMs: 30_000,
              costUsd: 2,
              costKnown: true,
              runs: [run({ status: 'success' })],
            }),
          ],
        }),
        repo({
          repo: 'o/two',
          url: `${BASE}/o/two`,
          items: [
            item({
              subject: { repo: 'o/two', number: 4, kind: 'issue' },
              runs: [],
              costUsd: 0,
              costKnown: true,
            }),
          ],
        }),
      ],
    })

    renderPage()
    await bodyRows()

    expect(stat('Threads')).toBe('3')
    expect(stat('Repositories')).toBe('2')
    expect(stat('In progress')).toBe('1')
    expect(stat('Agent time')).toBe('3m 30s')
    expect(stat('Spend')).toBe('$4.00')
  })

  it('shows spend as unknown, never as a short total, when any run is unmeasured', async () => {
    answers({
      repos: [
        repo({
          items: [
            item({
              subject: { repo: 'o/r', number: 1, kind: 'issue' },
              runs: [run()],
              costUsd: 3,
              costKnown: true,
            }),
            item({
              subject: { repo: 'o/r', number: 2, kind: 'issue' },
              runs: [run()],
              costUsd: null,
              costKnown: false,
            }),
          ],
        }),
      ],
    })

    renderPage()
    await bodyRows()

    expect(stat('Spend')).toBe('—')
    expect(screen.getByText('Some runs have no measured cost')).toBeDefined()
  })

  it('says so when nothing is tracked', async () => {
    answers({ repos: [] })

    renderPage()

    expect(await screen.findByText('No issues or pull requests worked on yet')).toBeDefined()
    expect(stat('Threads')).toBe('0')
    expect(screen.queryByText(/Showing /)).toBeNull()
  })

  // The plugin only observes, so an empty table is often an empty list of
  // observed groups — the answer says so, and the page shows the answer with the
  // way to change it rather than a bare zero.
  it("shows the empty answer's reason with a link to Settings", async () => {
    const REASON =
      "no groups are observed yet — set the groups to observe in the plugin's Settings or over MCP"
    get.mockResolvedValue({ repos: [], reason: REASON })

    renderPage()
    await screen.findByText('No issues or pull requests worked on yet')

    expect(screen.getByText(REASON)).toBeDefined()
    const settings = screen.getByRole('link', { name: 'Settings' })
    expect(settings.getAttribute('href')).toContain('settings')
    expect(screen.getByTestId('notice').getAttribute('data-variant')).toBe('info')
  })

  it('says nothing about groups when the answer carries no reason', async () => {
    answers({ repos: [] })

    renderPage()
    await screen.findByText('No issues or pull requests worked on yet')

    expect(screen.queryByRole('link', { name: 'Settings' })).toBeNull()
    expect(screen.queryByTestId('notice')).toBeNull()
  })

  it('reads the hand-off by the newest run of each role, and names the furthest one', async () => {
    // The refiner's newest run failed, a later refiner run succeeded, and the reviewer is
    // mid-run: the segments read the newest of each role, and the label names the reviewer
    // as the furthest stage.
    answers({
      repos: [
        repo({
          items: [
            item({
              runs: [
                run({ role: 'refiner', status: 'failure', start: ago(3 * 60 * 60_000) }),
                run({ role: 'refiner', status: 'success', start: ago(2 * 60 * 60_000) }),
              ],
              prs: [
                item({
                  subject: { repo: 'o/r', number: 265, kind: 'pull' },
                  url: `${BASE}/o/r/pull/265`,
                  runs: [run({ role: 'reviewer', status: 'running', start: ago(5 * 60_000) })],
                }),
              ],
            }),
          ],
        }),
      ],
    })

    renderPage()

    const [row] = await bodyRows()
    expect(
      within(row).getByRole('img', {
        name: 'Refine done, Develop not started, Review in progress',
      }),
    ).toBeDefined()
    expect(within(row).getByText('Review · in progress')).toBeDefined()
  })

  it('names a thread with no runs as not started, and a failed one as failed', async () => {
    answers({
      repos: [
        repo({
          items: [
            item({ subject: { repo: 'o/r', number: 1, kind: 'issue' }, runs: [] }),
            item({
              subject: { repo: 'o/r', number: 2, kind: 'issue' },
              runs: [run({ role: 'developer', status: 'failure' })],
            }),
          ],
        }),
      ],
    })

    renderPage()

    const [empty, failed] = await bodyRows()
    expect(within(empty).getByText('Not started')).toBeDefined()
    expect(within(empty).getByText('No runs')).toBeDefined()
    expect(within(failed).getByText('Develop · failed')).toBeDefined()
    expect(within(failed).getByText('Failed')).toBeDefined()
  })

  it('names a timed-out run as timed out, a queued one as queued, and a running one as running', async () => {
    answers({
      repos: [
        repo({
          items: [
            item({
              subject: { repo: 'o/r', number: 1, kind: 'issue' },
              runs: [run({ status: 'timeout' })],
            }),
            item({
              subject: { repo: 'o/r', number: 2, kind: 'issue' },
              runs: [run({ status: 'queued' })],
            }),
            item({
              subject: { repo: 'o/r', number: 3, kind: 'issue' },
              runs: [run({ status: 'running' })],
            }),
          ],
        }),
      ],
    })

    renderPage()

    const [timedOut, queued, running] = await bodyRows()
    expect(within(timedOut).getByText('Timed out')).toBeDefined()
    expect(within(queued).getByText('Queued')).toBeDefined()
    expect(within(running).getByText('Running')).toBeDefined()
  })

  it('counts Runs over the thread and reads the status off its newest run', async () => {
    // The item's own run finished two hours ago; the linked pull's run started five minutes
    // ago and is running — the thread is running, and a count of the item's runs alone would
    // miss the work the pull added to it.
    answers({
      repos: [
        repo({
          items: [
            item({
              runs: [run({ role: 'refiner', status: 'success', start: ago(2 * 60 * 60_000) })],
              prs: [
                item({
                  subject: { repo: 'o/r', number: 265, kind: 'pull' },
                  url: `${BASE}/o/r/pull/265`,
                  runs: [run({ role: 'developer', status: 'running', start: ago(5 * 60_000) })],
                }),
              ],
            }),
          ],
        }),
      ],
    })

    renderPage()

    const [row] = await bodyRows()
    expect(within(row).getByText('Running')).toBeDefined()
    expect(within(row).getByText('2')).toBeDefined()
  })

  it('says 0 runs when nothing ran', async () => {
    answers({ repos: [repo({ items: [item({ runs: [], prs: [] })] })] })

    renderPage()

    const [row] = await bodyRows()
    expect(within(row).getByText('0')).toBeDefined()
  })

  it('links each pull in the Linked PRs cell, not as a nested block', async () => {
    answers({
      repos: [
        repo({
          items: [
            item({
              prs: [
                item({
                  subject: { repo: 'o/r', number: 265, kind: 'pull' },
                  url: `${BASE}/o/r/pull/265`,
                }),
                item({
                  subject: { repo: 'o/r', number: 266, kind: 'pull' },
                  url: `${BASE}/o/r/pull/266`,
                }),
              ],
            }),
          ],
        }),
      ],
    })

    renderPage()

    const [row] = await bodyRows()
    const first = within(row).getByRole('link', { name: '#265' })
    const second = within(row).getByRole('link', { name: '#266' })
    expect(first.getAttribute('href')).toBe(`${BASE}/o/r/pull/265`)
    expect(second.getAttribute('href')).toBe(`${BASE}/o/r/pull/266`)
    // The nesting is data inside the row: one row, not a block inside a block.
    expect(row.querySelectorAll('.github-nested-pr')).toHaveLength(2)
  })

  it('renders plain text, not a link to nowhere, when the install has no web address', async () => {
    // An enterprise target with an empty host leaves every URL empty
    // (docs/work-view.md): the names must read as text, not as dead links.
    answers({
      repos: [
        repo({
          url: '',
          items: [
            item({
              url: '',
              prs: [
                item({
                  subject: { repo: 'o/r', number: 265, kind: 'pull' },
                  url: '',
                }),
              ],
            }),
          ],
        }),
      ],
    })

    renderPage()

    const [row] = await bodyRows()
    expect(within(row).queryAllByRole('link')).toHaveLength(0)
    expect(within(row).getByRole('button', { name: 'Fix something' })).toBeDefined()
    expect(within(row).getByText('o/r')).toBeDefined()
    expect(within(row).getByText('#265')).toBeDefined()
  })

  it('keeps the same number in two repos as two rows', async () => {
    // Issues and pulls share one number space per repo, not across repos: #264
    // in two repos is two threads, and a rowKey that dropped the repo would
    // collide React's keys and lose a row.
    answers({
      repos: [
        repo({ items: [item()] }),
        repo({
          repo: 'other/r',
          url: `${BASE}/other/r`,
          items: [
            item({
              subject: { repo: 'other/r', number: 264, kind: 'issue', title: 'Fix something' },
            }),
          ],
        }),
      ],
    })

    renderPage()

    const rows = await bodyRows()
    expect(rows).toHaveLength(2)
    expect(within(rows[0]).getByRole('link', { name: 'o/r' })).toBeDefined()
    expect(within(rows[1]).getByRole('link', { name: 'other/r' })).toBeDefined()
  })

  it('shows an unknown cost as —, never as $0', async () => {
    answers({
      repos: [
        repo({
          items: [item({ runs: [run()], costUsd: null, costKnown: false })],
        }),
      ],
    })

    renderPage()
    const [row] = await bodyRows()

    expect(within(row).getAllByText('—').length).toBeGreaterThan(0)
    expect(within(row).queryByText('$0')).toBeNull()
    expect(within(row).queryByText(/\$0(\.0+)?/)).toBeNull()
  })

  it('shows a cost that was measured', async () => {
    answers({
      repos: [
        repo({
          items: [
            item({
              subject: { repo: 'o/r', number: 264, kind: 'issue' },
              runs: [run()],
              costUsd: 0,
              costKnown: true,
            }),
            item({
              subject: { repo: 'o/r', number: 265, kind: 'pull' },
              runs: [run()],
              costUsd: 1.2,
              costKnown: true,
            }),
          ],
        }),
      ],
    })

    renderPage()
    const rows = await bodyRows()

    // A thread that really did cost nothing reads as $0.00 — which is only
    // meaningful because an unmeasured one never says that (C6).
    expect(within(rows[0]).getByText('$0.00')).toBeDefined()
    expect(within(rows[1]).getByText('$1.20')).toBeDefined()
  })

  it('opens every link in a new tab with no referrer', async () => {
    answers({
      repos: [
        repo({
          items: [
            item({
              prs: [
                item({
                  subject: { repo: 'o/r', number: 265, kind: 'pull' },
                  url: `${BASE}/o/r/pull/265`,
                }),
              ],
            }),
          ],
        }),
      ],
    })

    const { container } = renderPage()
    await screen.findByRole('link', { name: '#265' })

    const links = [...container.querySelectorAll('a')]
    expect(links.length).toBeGreaterThan(0)
    for (const link of links) {
      expect(link.getAttribute('target')).toBe('_blank')
      expect(link.getAttribute('rel')).toBe('noreferrer')
    }
  })

  it('carries no in-page title — the console frames the page title itself', async () => {
    answers({ repos: [repo()] })

    renderPage()
    await screen.findByTestId('register-table')

    expect(screen.queryByRole('heading')).toBeNull()
  })

  it('says so when the backend does not answer', async () => {
    get.mockRejectedValue(new Error('hub unavailable'))

    renderPage()

    expect(await screen.findByText('Could not reach work API')).toBeDefined()
  })

  it('emits only classes prefixed with github-', async () => {
    answers({ repos: [repo()] })

    const { container } = renderPage()
    await screen.findByRole('button', { name: 'Fix something' })

    const emitted = [...container.querySelectorAll('[class]')].flatMap((element) => [
      ...element.classList,
    ])
    expect(emitted.length).toBeGreaterThan(0)
    for (const cls of emitted) {
      expect(isAllowedClass(cls)).toBe(true)
    }
  })

  describe('views', () => {
    // One thread per view, plus one that is in progress and failed at once, so the tab
    // counts and the filtering are checked against each rule rather than one happy path.
    function viewsFixture(): WorkResponse {
      return {
        repos: [
          repo({
            items: [
              item({
                subject: { repo: 'o/r', number: 1, kind: 'issue', title: 'Moving' },
                runs: [run({ status: 'running' })],
              }),
              item({
                subject: { repo: 'o/r', number: 2, kind: 'issue', title: 'Broke' },
                runs: [run({ status: 'failure' })],
              }),
              item({
                subject: { repo: 'o/r', number: 3, kind: 'issue', title: 'Shipped' },
                runs: [run({ status: 'success' })],
              }),
              item({
                subject: { repo: 'o/r', number: 4, kind: 'issue', title: 'Mixed' },
                runs: [
                  run({ status: 'failure', start: ago(3 * 60 * 60_000) }),
                  run({ status: 'queued', start: ago(60_000) }),
                ],
              }),
            ],
          }),
        ],
      }
    }

    it('counts each view and filters the table to it', async () => {
      answers(viewsFixture())

      renderPage()
      await bodyRows()

      expect(screen.getByRole('tab', { name: 'All (4)' })).toBeDefined()
      expect(screen.getByRole('tab', { name: 'In progress (2)' })).toBeDefined()
      expect(screen.getByRole('tab', { name: 'Needs attention (1)' })).toBeDefined()
      expect(screen.getByRole('tab', { name: 'Done (1)' })).toBeDefined()

      fireEvent.click(screen.getByRole('tab', { name: 'In progress (2)' }))
      expect((await bodyRows()).map((row) => within(row).getByRole('button').textContent)).toEqual([
        'Moving',
        'Mixed',
      ])
      expect(
        screen.getByRole('tab', { name: 'In progress (2)' }).getAttribute('aria-selected'),
      ).toBe('true')

      fireEvent.click(screen.getByRole('tab', { name: 'Needs attention (1)' }))
      expect((await bodyRows()).map((row) => within(row).getByRole('button').textContent)).toEqual([
        'Broke',
      ])

      fireEvent.click(screen.getByRole('tab', { name: 'Done (1)' }))
      expect((await bodyRows()).map((row) => within(row).getByRole('button').textContent)).toEqual([
        'Shipped',
      ])
    })

    it('says so when the view is empty', async () => {
      answers({ repos: [repo({ items: [item({ runs: [run({ status: 'success' })] })] })] })

      renderPage()
      await bodyRows()
      fireEvent.click(screen.getByRole('tab', { name: 'In progress (0)' }))

      expect(await screen.findByText('No threads match this view.')).toBeDefined()
    })
  })

  describe('filters', () => {
    it('searches by title, and by number with or without the #', async () => {
      answers({
        repos: [
          repo({
            items: [
              item({
                subject: { repo: 'o/r', number: 264, kind: 'issue', title: 'Retry the webhook' },
              }),
              item({
                subject: { repo: 'o/r', number: 300, kind: 'issue', title: 'Paginate the list' },
              }),
            ],
          }),
        ],
      })

      renderPage()
      await bodyRows()
      const search = screen.getByLabelText('Search threads')

      fireEvent.change(search, { target: { value: 'webhook' } })
      expect((await bodyRows()).map((row) => within(row).getByRole('button').textContent)).toEqual([
        'Retry the webhook',
      ])

      fireEvent.change(search, { target: { value: '#300' } })
      expect((await bodyRows()).map((row) => within(row).getByRole('button').textContent)).toEqual([
        'Paginate the list',
      ])
    })

    it('filters by repository and by role, with the choices taken from the data', async () => {
      answers({
        repos: [
          repo({
            items: [
              item({
                subject: { repo: 'o/r', number: 1, kind: 'issue', title: 'Refined' },
                runs: [run({ role: 'refiner' })],
              }),
            ],
          }),
          repo({
            repo: 'o/two',
            url: `${BASE}/o/two`,
            items: [
              item({
                subject: { repo: 'o/two', number: 2, kind: 'issue', title: 'Reviewed' },
                runs: [run({ role: 'sre' }), run({ role: 'reviewer' })],
              }),
            ],
          }),
        ],
      })

      renderPage()
      await bodyRows()

      const repos = screen.getByLabelText('Repository') as HTMLSelectElement
      expect([...repos.options].map((option) => option.textContent)).toEqual([
        'All repositories',
        'o/r',
        'o/two',
      ])
      fireEvent.change(repos, { target: { value: 'o/two' } })
      expect((await bodyRows()).map((row) => within(row).getByRole('button').textContent)).toEqual([
        'Reviewed',
      ])

      fireEvent.change(repos, { target: { value: '' } })
      const roles = screen.getByLabelText('Role') as HTMLSelectElement
      expect([...roles.options].map((option) => option.textContent)).toEqual([
        'Any role',
        'Refiner',
        'Reviewer',
        'Sre',
      ])
      fireEvent.change(roles, { target: { value: 'sre' } })
      expect((await bodyRows()).map((row) => within(row).getByRole('button').textContent)).toEqual([
        'Reviewed',
      ])
    })
  })

  describe('paging', () => {
    it('shows one page of 25 by default, and says which threads it shows', async () => {
      answers({ repos: [repo({ items: manyItems(51) })] })

      renderPage()

      // Page one shows the 25 newest rows; the rest wait for Next.
      const rows = await bodyRows()
      expect(rows).toHaveLength(25)
      expect(within(rows[0]).getByRole('button', { name: 'Issue 1' })).toBeDefined()
      expect(screen.queryByRole('button', { name: 'Issue 26' })).toBeNull()
      expect(screen.getByText('Showing 1–25 of 51 threads')).toBeDefined()

      fireEvent.click(screen.getByRole('button', { name: 'Next page' }))

      const second = await bodyRows()
      expect(second).toHaveLength(25)
      expect(within(second[0]).getByRole('button', { name: 'Issue 26' })).toBeDefined()
      expect(screen.getByText('Showing 26–50 of 51 threads')).toBeDefined()
    })

    it('offers 25, 50 and 100 rows a page, and returns to the first page when it changes', async () => {
      answers({ repos: [repo({ items: manyItems(120) })] })

      renderPage()
      await bodyRows()
      const size = screen.getByLabelText('Rows per page') as HTMLSelectElement
      expect([...size.options].map((option) => option.value)).toEqual(['25', '50', '100'])

      fireEvent.click(screen.getByRole('button', { name: 'Next page' }))
      fireEvent.change(size, { target: { value: '100' } })

      expect(await bodyRows()).toHaveLength(100)
      expect(screen.getByText('Showing 1–100 of 120 threads')).toBeDefined()
    })

    it('disables Previous on the first page and Next on the last, with icon buttons named by their action', async () => {
      answers({ repos: [repo({ items: manyItems(60) })] })

      renderPage()
      await bodyRows()

      const prev = screen.getByRole('button', { name: 'Previous page' })
      const next = screen.getByRole('button', { name: 'Next page' })
      expect(prev.hasAttribute('disabled')).toBe(true)
      expect(next.hasAttribute('disabled')).toBe(false)

      fireEvent.click(next)
      expect(prev.hasAttribute('disabled')).toBe(false)
      expect(screen.getByText('Showing 26–50 of 60 threads')).toBeDefined()

      fireEvent.click(next)
      expect(screen.getByRole('button', { name: 'Next page' }).hasAttribute('disabled')).toBe(true)
      expect(screen.getByText('Showing 51–60 of 60 threads')).toBeDefined()
    })

    it('counts the summary off every thread, not just the page shown', async () => {
      answers({ repos: [repo({ items: manyItems(51) })] })

      renderPage()
      await bodyRows()
      expect(stat('Threads')).toBe('51')

      fireEvent.click(screen.getByRole('button', { name: 'Next page' }))
      await bodyRows()
      expect(stat('Threads')).toBe('51')
    })

    it('returns to the first page when a filter changes', async () => {
      answers({ repos: [repo({ items: manyItems(60) })] })

      renderPage()
      await bodyRows()
      fireEvent.click(screen.getByRole('button', { name: 'Next page' }))
      expect(screen.getByText('Showing 26–50 of 60 threads')).toBeDefined()

      fireEvent.change(screen.getByLabelText('Search threads'), { target: { value: 'Issue' } })

      expect(await bodyRows()).toHaveLength(25)
      expect(screen.getByText('Showing 1–25 of 60 threads')).toBeDefined()
    })
  })

  describe('detail panel', () => {
    // A thread with a run on it and a linked pull request with its own run, so the panel
    // has a history to show, a pull to open, and a run that belongs to the pull.
    function threadFixture(): WorkResponse {
      return {
        repos: [
          repo({
            items: [
              item({
                subject: { repo: 'o/r', number: 264, kind: 'issue', title: 'Fix something' },
                durationMs: 185_000,
                costUsd: 1.2,
                costKnown: true,
                runs: [
                  run({
                    id: 'inv-refine',
                    agent: 'refiner-bot',
                    role: 'refiner',
                    status: 'success',
                    start: ago(2 * 60 * 60_000),
                    durationMs: 60_000,
                    costUsd: 0.4,
                    costKnown: true,
                    subject: { repo: 'o/r', number: 264, kind: 'issue' },
                  }),
                ],
                prs: [
                  item({
                    subject: { repo: 'o/r', number: 265, kind: 'pull', title: 'The fix' },
                    url: `${BASE}/o/r/pull/265`,
                    durationMs: 90_000,
                    costUsd: 0.8,
                    costKnown: true,
                    runs: [
                      run({
                        id: 'inv-dev',
                        agent: 'dev-bot',
                        role: 'developer',
                        status: 'running',
                        start: ago(5 * 60_000),
                        subject: { repo: 'o/r', number: 265, kind: 'pull' },
                      }),
                    ],
                  }),
                ],
              }),
            ],
          }),
        ],
      }
    }

    it('opens the thread in a side panel when its row is clicked', async () => {
      answers(threadFixture())

      renderPage()
      const [row] = await bodyRows()
      expect(screen.queryByRole('region', { name: 'Thread details' })).toBeNull()

      fireEvent.click(within(row).getByText('#264'))

      const panel = detail()
      expect(within(panel).getByRole('heading', { name: 'Fix something' })).toBeDefined()
      expect(panel.textContent).toContain('Issue · o/r #264')
      expect((await bodyRows())[0].className).toContain('github-row-selected')
    })

    it('opens the panel from the title button too, and closes it again', async () => {
      answers(threadFixture())

      renderPage()
      await bodyRows()
      fireEvent.click(screen.getByRole('button', { name: 'Fix something' }))
      expect(detail()).toBeDefined()

      fireEvent.click(screen.getByRole('button', { name: 'Close details' }))
      expect(screen.queryByRole('region', { name: 'Thread details' })).toBeNull()
    })

    it('leaves the table alone when an external link is clicked', async () => {
      answers(threadFixture())

      renderPage()
      const [row] = await bodyRows()
      fireEvent.click(within(row).getByRole('link', { name: 'Open issue #264 on GitHub' }))

      expect(screen.queryByRole('region', { name: 'Thread details' })).toBeNull()
    })

    it('shows the status, the cost and time, the run count, and a link to GitHub', async () => {
      answers(threadFixture())

      renderPage()
      await bodyRows()
      fireEvent.click(screen.getByRole('button', { name: 'Fix something' }))

      const panel = detail()
      expect(
        within(panel).getByRole('link', { name: 'Open on GitHub ↗' }).getAttribute('href'),
      ).toBe(`${BASE}/o/r/issues/264`)
      // The cards read the thread: the issue's own $1.20 plus the $0.80 its nested pull ran for,
      // its 3m 05s plus the pull's 1m 30s, and both runs.
      expect(within(panel).getByText('Cost').nextElementSibling?.textContent).toBe('$2.00')
      expect(within(panel).getByText('Agent time').nextElementSibling?.textContent).toBe('4m 35s')
      expect(within(panel).getByText('Runs').nextElementSibling?.textContent).toBe('2')
      // The split line under the cards keeps the item's own figures and each pull's readable.
      const split = panel.querySelector('.github-detail-split')
      if (split === null) throw new Error('no split line')
      expect(split.textContent).toContain('Thread totals include 1 linked pull request')
      expect(split.textContent).toContain('This issue: $1.20 · 1 run · 3m 05s')
      expect(split.textContent).toContain('#265: $0.80 · 1 run · 1m 30s')
      // The thread's pill, the developer's run pill, and the linked pull's row in the list all
      // read Running.
      expect(within(panel).getAllByText('Running')).toHaveLength(3)
    })

    it("lists the thread's runs newest first, with the agent, when, duration, cost and id", async () => {
      answers(threadFixture())

      renderPage()
      await bodyRows()
      fireEvent.click(screen.getByRole('button', { name: 'Fix something' }))

      const history = within(detail()).getByRole('list')
      const entries = within(history).getAllByRole('listitem')
      expect(entries).toHaveLength(2)
      expect(entries[0].textContent).toContain('developer')
      expect(entries[0].textContent).toContain('dev-bot')
      expect(entries[0].textContent).toContain('#265')
      expect(entries[0].textContent).toContain('inv-dev')
      expect(entries[1].textContent).toContain('refiner-bot')
      expect(entries[1].textContent).toContain('1m 00s')
      expect(entries[1].textContent).toContain('$0.40')
      // The issue's own run is on the issue, so its entry names no other thread.
      expect(entries[1].textContent).not.toContain('#264')
    })

    it('opens a linked pull request in the same panel, and links back to its issue', async () => {
      answers(threadFixture())

      renderPage()
      await bodyRows()
      fireEvent.click(screen.getByRole('button', { name: 'Fix something' }))
      fireEvent.click(within(detail()).getByRole('button', { name: /#265 The fix/ }))

      const panel = detail()
      expect(panel.textContent).toContain('Pull request · o/r #265')
      expect(within(panel).getByRole('heading', { name: 'The fix' })).toBeDefined()
      expect(
        within(panel).getByRole('link', { name: 'Open on GitHub ↗' }).getAttribute('href'),
      ).toBe(`${BASE}/o/r/pull/265`)

      fireEvent.click(within(panel).getByRole('button', { name: /#264 Fix something/ }))
      expect(within(detail()).getByRole('heading', { name: 'Fix something' })).toBeDefined()
    })

    it('shows no split line for a thread with nothing nested under it', async () => {
      // A pull that references no issue is its own thread, so the cards are already the whole
      // story and there is nothing to split out.
      answers({
        repos: [
          repo({
            items: [
              item({
                subject: { repo: 'o/r', number: 265, kind: 'pull', title: 'The fix' },
                url: `${BASE}/o/r/pull/265`,
                durationMs: 90_000,
                costUsd: 0.8,
                costKnown: true,
                runs: [
                  run({ status: 'success', subject: { repo: 'o/r', number: 265, kind: 'pull' } }),
                ],
              }),
            ],
          }),
        ],
      })

      renderPage()
      await bodyRows()
      fireEvent.click(screen.getByRole('button', { name: 'The fix' }))

      const panel = detail()
      expect(panel.querySelector('.github-detail-split')).toBeNull()
      expect(within(panel).getByText('Cost').nextElementSibling?.textContent).toBe('$0.80')
    })

    it('says there are no runs when the thread has none', async () => {
      answers({ repos: [repo({ items: [item({ runs: [] })] })] })

      renderPage()
      await bodyRows()
      fireEvent.click(screen.getByRole('button', { name: 'Fix something' }))

      expect(screen.getByText('No runs on this thread yet.')).toBeDefined()
    })
  })

  describe('export', () => {
    it('downloads the filtered threads as CSV, not just the page shown', async () => {
      answers({
        repos: [
          repo({
            items: [
              item({
                subject: { repo: 'o/r', number: 1, kind: 'issue', title: 'Keep, this' },
                runs: [run({ status: 'running' })],
              }),
              item({
                subject: { repo: 'o/r', number: 2, kind: 'issue', title: 'Not this' },
                runs: [run({ status: 'success' })],
              }),
            ],
          }),
        ],
      })

      const createObjectURL = vi.fn((_blob: Blob) => 'blob:work')
      Object.assign(URL, { createObjectURL, revokeObjectURL: vi.fn() })
      const clicked: HTMLAnchorElement[] = []
      vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
        this: HTMLAnchorElement,
      ) {
        clicked.push(this)
      })

      renderPage()
      await bodyRows()
      fireEvent.click(screen.getByRole('tab', { name: 'In progress (1)' }))
      await bodyRows()
      fireEvent.click(screen.getByRole('button', { name: 'Export CSV' }))

      expect(clicked).toHaveLength(1)
      expect(clicked[0].download).toBe('github-work-threads.csv')
      expect(clicked[0].href).toBe('blob:work')
      const text = await (createObjectURL.mock.calls[0][0] as Blob).text()
      // The cost cell is empty, not "—": a dash in a numeric column breaks spreadsheet sums.
      expect(text).toBe(
        [
          'kind,number,title,repo,status,runs,agent time,cost,last activity',
          'issue,1,"Keep, this",o/r,Running,1,0s,,2026-10-22T00:00:00Z',
          '',
        ].join('\r\n'),
      )
      vi.restoreAllMocks()
    })
  })
})
