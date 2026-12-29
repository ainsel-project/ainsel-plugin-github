// The grid a set of fields (or KPI tiles) flows into: as many columns as fit at
// `min` px, so a narrow console stacks them and a wide one puts them side by
// side. The template string is the one the pages write inline today — the
// recurring grid bugs were three pages each retyping it; with one owner, the
// floor and the gap are the page's only choices.
import type { CSSProperties, ReactNode } from "react";

export function FieldGrid(props: {
  // Column floor in px. The grids in use name 170 (Live's KPIs), 240 (Settings'
  // diff columns) and 260 (the setup form).
  min: number;
  gap: number | string;
  // Extra per-page overrides — the setup form's grid adds `minWidth: 0` so the
  // grid can shrink inside a flex column.
  style?: CSSProperties;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div
      className={props.className}
      style={{
        display: "grid",
        gridTemplateColumns: `repeat(auto-fit, minmax(${props.min}px, 1fr))`,
        gap: props.gap,
        ...props.style,
      }}
    >
      {props.children}
    </div>
  );
}
