import { describe, expect, it } from 'vitest'
import fs from 'node:fs'
import path from 'node:path'

// The docs are the site's content, so they are checked here rather than by a
// reader: the sidebar must name files that exist, every file must be reachable
// from the sidebar, and no doc may link to a slug that has no page. All three
// fail silently in the published site — an empty page, an orphan, a dead click —
// and all three are a one-line fix when a test says which line.

const docsDir = path.resolve(process.cwd(), '../docs')

// Only the top level: `docs/design/` and `docs/plans/` are not published (see
// vite.config.ts), so the sidebar does not name them and their links are not the
// site's to keep honest.
const files = fs.readdirSync(docsDir).filter((f) => f.endsWith('.md'))

const sidebar = fs.readFileSync(path.join(docsDir, '_sidebar.md'), 'utf8')

/** Link targets in a markdown file, with code stripped first: a `[example](text)`
 *  inside a fence or an inline span is an example of markdown, not a link — and
 *  the docs are full of instructions that write markdown out as text. */
function linksIn(source: string): string[] {
  const withoutCode = source.replace(/^```[\s\S]*?^```$/gm, '').replace(/`[^`\n]*`/g, '')
  const out: string[] = []
  for (const m of withoutCode.matchAll(/(?<!!)\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)/g)) {
    out.push(m[1])
  }
  return out
}

/** A target that points at another doc rather than the outside world. */
function isInternalDocLink(target: string): boolean {
  return !/^(https?:|mailto:|#|data:)/.test(target) && !/^\.\.?\//.test(target)
}

/** The file a doc link names, with any anchor and a `.md` suffix taken off. */
function targetFile(target: string): string {
  return `${target.split('#')[0].replace(/\.md$/, '')}.md`
}

/** The ids a rendered doc gives its headings — the rule in `DocsPage.tsx`, repeated here:
 *  inline markers stripped, then GitHub's slug, then a counter on a repeat. A link to
 *  `#something-else` renders as a click that goes nowhere, which is the quietest way for
 *  a doc to be wrong: nothing 404s, the reader simply never arrives. */
function headingIds(source: string): Set<string> {
  const prose = source.replace(/^```[\s\S]*?^```$/gm, '')
  const seen = new Map<string, number>()
  const ids = new Set<string>()
  for (const m of prose.matchAll(/^#{1,6}\s+(.*)$/gm)) {
    const base = m[1]
      .replace(/[`*_~]/g, '')
      .trim()
      .toLowerCase()
      .replace(/[^\w\s-]/g, '')
      .replace(/\s+/g, '-')
      .replace(/-+/g, '-')
      .replace(/^-|-$/g, '')
    const n = seen.get(base) ?? 0
    seen.set(base, n + 1)
    ids.add(n === 0 ? base : `${base}-${n}`)
  }
  return ids
}

describe('docs/', () => {
  it('has a markdown file for every entry in the sidebar', () => {
    const missing = linksIn(sidebar)
      .map(targetFile)
      .filter((file) => !fs.existsSync(path.join(docsDir, file)))
    expect(missing).toEqual([])
  })

  it('reaches every published doc from the sidebar', () => {
    const linked = new Set(linksIn(sidebar).map(targetFile))
    // _sidebar.md is the navigation itself, not a page it points at.
    const orphans = files
      .filter((f) => f !== '_sidebar.md')
      .filter((f) => !linked.has(f))
      .map((f) => f.replace(/\.md$/, ''))
    expect(orphans).toEqual([])
  })

  it('links only to docs that exist', () => {
    const broken: string[] = []
    for (const file of files) {
      if (file === '_sidebar.md') continue
      const source = fs.readFileSync(path.join(docsDir, file), 'utf8')
      for (const target of linksIn(source)) {
        if (!isInternalDocLink(target)) continue
        if (!fs.existsSync(path.join(docsDir, targetFile(target)))) {
          broken.push(`${file} -> ${target}`)
        }
      }
    }
    expect(broken).toEqual([])
  })

  it('opens every doc with a title heading', () => {
    const untitled = files
      .filter((f) => f !== '_sidebar.md')
      .filter((f) => !/^#\s+\S/m.test(fs.readFileSync(path.join(docsDir, f), 'utf8')))
    expect(untitled).toEqual([])
  })

  it('links only to headings that exist', () => {
    const cache = new Map<string, Set<string>>()
    const broken: string[] = []
    for (const file of files) {
      if (file === '_sidebar.md') continue
      const source = fs.readFileSync(path.join(docsDir, file), 'utf8')
      for (const target of linksIn(source)) {
        if (/^(https?:|mailto:|data:)/.test(target)) continue
        const [head, anchor] = target.split('#')
        if (!anchor) continue
        const name = targetFile(head || file)
        const doc = path.join(docsDir, name)
        if (!fs.existsSync(doc)) continue // a missing page is the check above's find
        let ids = cache.get(name)
        if (!ids) {
          ids = headingIds(fs.readFileSync(doc, 'utf8'))
          cache.set(name, ids)
        }
        if (!ids.has(anchor)) broken.push(`${file} -> ${target}`)
      }
    }
    expect(broken).toEqual([])
  })
})
