// The scrollable frame a wide table sits in: the outer div owns the horizontal
// scroll, the inner one the floor width below which the scroll starts. Every
// RegisterTable the pages draw is wrapped in exactly this pair; the floor
// differs per table (Live 1040/960, Settings 640), so it is a prop, verbatim.
import type { CSSProperties, MouseEventHandler, ReactNode } from 'react'

export function Table(props: {
  // The width below which the table stops shrinking and starts scrolling.
  // Omit it for a table that only scrolls (the work list has no floor).
  minWidth?: number
  className?: string
  onClick?: MouseEventHandler<HTMLDivElement>
  // Extra per-page overrides on the scroller — Live's second table adds `marginTop: 12`.
  style?: CSSProperties
  children: ReactNode
}) {
  const body =
    props.minWidth === undefined ? (
      props.children
    ) : (
      <div style={{ minWidth: props.minWidth }}>{props.children}</div>
    )
  return (
    <div
      className={props.className}
      onClick={props.onClick}
      style={{ overflowX: 'auto', ...props.style }}
    >
      {body}
    </div>
  )
}
