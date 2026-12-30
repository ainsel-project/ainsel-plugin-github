import { describe, expect, it } from 'vitest'
import type { Item, Run } from './api'
import {
  allRuns,
  csvCell,
  handoff,
  handoffLabel,
  matchesFilters,
  roleOptions,
  statusOf,
  threadTotals,
  toCsv,
  totalsOf,
  type Row,
} from './workThreads'

// These tests pin the rules the Issues & PRs page reads its threads by. The page's own tests
// check what is drawn; these check the numbers and the words behind it, one rule at a time.

function run(overrides: Partial<Run> = {}): Run {
  return {
    id: 'r',
    agent: 'a-1',
    role: 'developer',
    status: 'success',
    connector: 'c',
    start: '2026-10-22T10:00:00Z',
    costKnown: false,
    subject: { repo: 'o/r', number: 1, kind: 'issue' },
    url: '',
    ...overrides,
  }
}

function item(overrides: Partial<Item> = {}): Item {
  return {
    subject: { repo: 'o/r', number: 1, kind: 'issue', title: 'Thread' },
    url: 'https://github.com/o/r/issues/1',
    runs: [],
    durationMs: 0,
    costUsd: null,
    costKnown: false,
    lastActivity: '2026-10-22T10:00:00Z',
    prs: [],
    ...overrides,
  }
}

function row(overrides: Partial<Item> = {}): Row {
  return { item: item(overrides), repoUrl: 'https://github.com/o/r' }
}

describe('threadTotals', () => {
  it("adds each nested pull request's runs, time and cost to the item's own", () => {
    const issue = item({
      runs: [run(), run()],
      durationMs: 100_000,
      costUsd: 0.25,
      costKnown: true,
      prs: [
        item({
          subject: { repo: 'o/r', number: 2, kind: 'pull' },
          runs: [run()],
          durationMs: 50_000,
          costUsd: 0.125,
          costKnown: true,
        }),
      ],
    })

    expect(threadTotals(issue)).toEqual({
      runs: 3,
      durationMs: 150_000,
      costUsd: 0.375,
      costKnown: true,
    })
  })

  it("is the item's own numbers when nothing is nested under it", () => {
    const solo = item({ runs: [run(), run()], durationMs: 100_000, costUsd: 0.25, costKnown: true })

    expect(threadTotals(solo)).toEqual({
      runs: 2,
      durationMs: 100_000,
      costUsd: 0.25,
      costKnown: true,
    })
  })

  it('leaves the cost unknown when any nested pull request has an unpriced run', () => {
    // One run nobody priced makes the thread unknown rather than partly billed, the same rule
    // the item level already follows for the item's own runs.
    const issue = item({
      runs: [run(), run()],
      durationMs: 100_000,
      costUsd: 0.25,
      costKnown: true,
      prs: [
        item({
          subject: { repo: 'o/r', number: 2, kind: 'pull' },
          runs: [run()],
          durationMs: 50_000,
          costUsd: null,
          costKnown: false,
        }),
      ],
    })

    const totals = threadTotals(issue)
    expect(totals.costKnown).toBe(false)
    expect(totals.costUsd).toBeNull()
    // The counts do not depend on the price.
    expect(totals.runs).toBe(3)
    expect(totals.durationMs).toBe(150_000)
  })

  it('adds nothing for an item with no runs, and does not make the cost unknown', () => {
    // The item work.go builds to hold a pull request has no runs of its own and no cost to
    // know; the pull request's priced run is still a known cost for the thread.
    const issue = item({
      prs: [
        item({
          subject: { repo: 'o/r', number: 2, kind: 'pull' },
          runs: [run()],
          durationMs: 50_000,
          costUsd: 0.125,
          costKnown: true,
        }),
      ],
    })

    expect(threadTotals(issue)).toEqual({
      runs: 1,
      durationMs: 50_000,
      costUsd: 0.125,
      costKnown: true,
    })
  })

  it('has nothing to price for a thread nobody ran', () => {
    const totals = threadTotals(item())

    expect(totals.runs).toBe(0)
    expect(totals.costUsd).toBeNull()
    // Empty rather than unknown: formatCost turns the null into a dash, not a $0.00.
    expect(totals.costKnown).toBe(true)
  })
})

describe('totalsOf', () => {
  it("adds a nested pull request's time and cost in once, beside its issue's own", () => {
    const issue = item({
      runs: [run()],
      durationMs: 60_000,
      costUsd: 1,
      costKnown: true,
      prs: [
        item({
          subject: { repo: 'o/r', number: 2, kind: 'pull' },
          runs: [run()],
          durationMs: 120_000,
          costUsd: 0.5,
          costKnown: true,
        }),
      ],
    })

    const totals = totalsOf([{ item: issue, repoUrl: '' }])

    expect(totals.threads).toBe(1)
    expect(totals.agentMs).toBe(180_000)
    expect(totals.spendUsd).toBe(1.5)
    expect(totals.spendKnown).toBe(true)
  })

  it("is the sum of the rows' thread totals, each run counted once", () => {
    // The strip and the rows are the same money added two ways: what the rows show, the strip
    // says.
    const rows: Row[] = [
      row({
        runs: [run()],
        durationMs: 60_000,
        costUsd: 1,
        costKnown: true,
        prs: [
          item({
            subject: { repo: 'o/r', number: 2, kind: 'pull' },
            runs: [run()],
            durationMs: 30_000,
            costUsd: 0.25,
            costKnown: true,
          }),
        ],
      }),
      row({
        subject: { repo: 'o/two', number: 3, kind: 'issue' },
        runs: [run()],
        durationMs: 10_000,
        costUsd: 0.5,
        costKnown: true,
      }),
    ]

    const totals = totalsOf(rows)
    const sum = rows.reduce((acc, r) => acc + (threadTotals(r.item).costUsd ?? 0), 0)

    expect(totals.spendUsd).toBeCloseTo(sum, 10)
    expect(totals.spendKnown).toBe(true)
    expect(totals.agentMs).toBe(100_000)
  })

  it('makes the spend unknown when any run in any thread is unmeasured, never a short total', () => {
    const totals = totalsOf([
      { item: item({ runs: [run()], costUsd: 3, costKnown: true }), repoUrl: '' },
      {
        item: item({
          subject: { repo: 'o/r', number: 9, kind: 'issue' },
          runs: [run()],
          costUsd: null,
          costKnown: false,
        }),
        repoUrl: '',
      },
    ])

    expect(totals.spendKnown).toBe(false)
  })

  it('does not let a thread nobody ran make the spend unknown', () => {
    // A placeholder item with no runs has no cost to know — it is empty, not unpriced.
    const totals = totalsOf([
      { item: item({ runs: [run()], costUsd: 3, costKnown: true }), repoUrl: '' },
      { item: item({ subject: { repo: 'o/r', number: 9, kind: 'issue' } }), repoUrl: '' },
    ])

    expect(totals.spendKnown).toBe(true)
    expect(totals.spendUsd).toBe(3)
  })

  it('counts the repositories and the threads in progress off the rows', () => {
    const totals = totalsOf([
      { item: item({ runs: [run({ status: 'running' })] }), repoUrl: '' },
      { item: item({ subject: { repo: 'o/two', number: 3, kind: 'issue' } }), repoUrl: '' },
    ])

    expect(totals.repos).toBe(2)
    expect(totals.inProgress).toBe(1)
  })
})

describe('thread status', () => {
  it('reads the newest run, not the oldest one', () => {
    const runs = [
      run({ status: 'failure', start: '2026-10-22T08:00:00Z' }),
      run({ status: 'success', start: '2026-10-22T09:00:00Z' }),
    ]

    expect(statusOf(runs[1])).toEqual({ label: 'Succeeded', tone: 'done' })
    expect(allRuns(item({ runs })).length).toBe(2)
  })

  it("names the hub's two failure statuses, and treats a status it does not know as still going", () => {
    expect(statusOf(run({ status: 'failure' })).label).toBe('Failed')
    expect(statusOf(run({ status: 'timeout' })).label).toBe('Timed out')
    expect(statusOf(run({ status: 'pending-retry' })).tone).toBe('active')
  })
})

describe('hand-off', () => {
  it("reads each role's newest run, and names the furthest role that has one", () => {
    const hand = handoff(
      item({
        runs: [
          run({ role: 'refiner', status: 'success', start: '2026-10-22T08:00:00Z' }),
          run({ role: 'developer', status: 'queued', start: '2026-10-22T09:00:00Z' }),
          run({ role: 'developer', status: 'success', start: '2026-10-22T07:00:00Z' }),
        ],
      }),
    )

    expect(hand.map((segment) => segment.stage)).toEqual(['done', 'queued', 'pending'])
    expect(handoffLabel(hand)).toBe('Develop · queued')
  })

  it('says not started when no role has run, and leaves a role it does not name out of the segments', () => {
    expect(handoffLabel(handoff(item()))).toBe('Not started')
    expect(
      handoff(item({ runs: [run({ role: 'sre', status: 'success' })] })).map((s) => s.role),
    ).toEqual(['refiner', 'developer', 'reviewer'])
  })
})

describe('filters', () => {
  it('matches a number with or without the leading hash, and a title in any case', () => {
    const thread = row({
      subject: { repo: 'o/r', number: 264, kind: 'issue', title: 'Retry the Webhook' },
    })
    const none = { view: 'all', query: '', repo: '', role: '' } as const

    expect(matchesFilters(thread, { ...none, query: '#264' })).toBe(true)
    expect(matchesFilters(thread, { ...none, query: '264' })).toBe(true)
    expect(matchesFilters(thread, { ...none, query: 'webhook' })).toBe(true)
    expect(matchesFilters(thread, { ...none, query: '265' })).toBe(false)
  })

  it('offers the roles the runs carry, the hand-off roles first in their order', () => {
    const rows = [
      row({ runs: [run({ role: 'sre' }), run({ role: 'reviewer' })] }),
      row({ runs: [run({ role: 'refiner' }), run({ role: 'developer' })] }),
    ]

    expect(roleOptions(rows)).toEqual(['refiner', 'developer', 'reviewer', 'sre'])
  })
})

describe('toCsv', () => {
  it('writes the header and one line per thread, quoting what needs quoting', () => {
    const csv = toCsv([
      {
        item: item({
          subject: { repo: 'o/r', number: 7, kind: 'pull', title: 'Say "hi", twice' },
          runs: [run({ status: 'failure' })],
          durationMs: 65_000,
          costUsd: 0.5,
          costKnown: true,
        }),
        repoUrl: '',
      },
    ])

    // Cost is a plain number of dollars, not the table's "$0.50", so a spreadsheet can add it up.
    expect(csv).toBe(
      [
        'kind,number,title,repo,status,runs,agent time,cost,last activity',
        'pull,7,"Say ""hi"", twice",o/r,Failed,1,1m 05s,0.50,2026-10-22T10:00:00Z',
        '',
      ].join('\r\n'),
    )
  })

  it("writes the thread's totals, and leaves the cost empty when the thread cannot be priced", () => {
    // An empty cell rather than a dash: a "—" in a numeric column breaks spreadsheet sums.
    const csv = toCsv([
      {
        item: item({
          runs: [run()],
          durationMs: 60_000,
          costUsd: 0.25,
          costKnown: true,
          prs: [
            item({
              subject: { repo: 'o/r', number: 2, kind: 'pull' },
              runs: [run()],
              durationMs: 30_000,
              costUsd: null,
              costKnown: false,
            }),
          ],
        }),
        repoUrl: '',
      },
    ])

    expect(csv).toContain('issue,1,Thread,o/r,Succeeded,2,1m 30s,,2026-10-22T10:00:00Z')
  })

  it('does not let a title read as a formula in a spreadsheet', () => {
    // The apostrophe goes first, then the quoting the quote marks need.
    expect(csvCell('=HYPERLINK("x")')).toBe('"\'=HYPERLINK(""x"")"')
    expect(csvCell('+1 for this')).toBe("'+1 for this")
    expect(csvCell('plain')).toBe('plain')
  })
})
