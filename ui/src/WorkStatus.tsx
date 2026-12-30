import type { CSSProperties } from 'react'
import type { Stage, Tone } from './workThreads'

// The status pill and the hand-off segment colours the Issues & PRs page and its detail
// panel share. They are hand-drawn rather than the SDK Tag, because the Tag's variants
// have no tone for a run in progress: the blue that marks active work is the one state an
// operator scans for, and it must not read as the grey of a thread with no runs.
//
// Every colour is a console theme token, or a tint of one, so the bundle stays free of
// literal colours (the bundle test refuses them).
const PILL_BASE: CSSProperties = {
  display: 'inline-flex',
  alignItems: 'center',
  gap: 6,
  padding: '2px 8px',
  borderRadius: 'var(--radius-pill)',
  fontSize: 12,
  fontWeight: 500,
  whiteSpace: 'nowrap',
}

const TONE_STYLE: Record<Tone, CSSProperties> = {
  active: { background: 'var(--signal-haze)', color: 'var(--signal-ink)' },
  queued: { background: 'var(--warn-haze)', color: 'var(--warn-ink)' },
  failed: {
    background: 'color-mix(in srgb, var(--err) 12%, transparent)',
    color: 'var(--err)',
  },
  done: {
    background: 'color-mix(in srgb, var(--ok) 12%, transparent)',
    color: 'var(--ok)',
  },
  idle: { background: 'var(--paper-2)', color: 'var(--ink-3)' },
}

export function StatusPill({ label, tone }: { label: string; tone: Tone }) {
  return (
    <span className="github-pill" style={{ ...PILL_BASE, ...TONE_STYLE[tone] }}>
      {label}
    </span>
  )
}

// The colour of one hand-off segment, by the state of that role's newest run. A role with
// no run is a pale bar, not a blank: the three segments always show all three roles, so an
// absent role reads as "not reached yet" rather than as a missing column.
export const STAGE_COLOR: Record<Stage, string> = {
  done: 'var(--ok)',
  active: 'var(--signal)',
  queued: 'var(--warn)',
  failed: 'var(--err)',
  pending: 'var(--rule-soft)',
}

// The monospace face for numbers and run ids, so a column of them lines up and reads as an
// identifier rather than as prose.
export const MONO_STYLE: CSSProperties = {
  fontFamily: 'var(--mono, ui-monospace, monospace)',
  fontSize: 12,
}

// The square icon-only button the close and pager controls share. It carries no text, so
// its aria-label is what names it to a screen reader.
export const ICON_BUTTON_STYLE: CSSProperties = {
  width: 32,
  height: 32,
  padding: 0,
  display: 'inline-flex',
  alignItems: 'center',
  justifyContent: 'center',
  border: '1px solid var(--rule-soft)',
  borderRadius: 'var(--radius-sm)',
  background: 'var(--paper)',
  color: 'var(--ink-2)',
  cursor: 'pointer',
  flex: '0 0 auto',
}
