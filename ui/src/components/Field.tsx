// One labelled control: the field's name, what it is for, and the control itself.
// The styles are hoisted verbatim from the pages' repeated inline blocks — the
// label face and help line the settings rows use, the column stack the setup
// steps lay their fields into — so a page adopting this kit renders exactly the
// markup it had. Nothing here normalises a spacing or colour value: a kit that
// tidied numbers would smuggle a visual change into a refactor.
import type { CSSProperties, ReactNode } from "react";

// The label the settings rows draw beside (or above) their control: the page ink
// at reading size, medium weight so it groups with the control without shouting
// over the section headings.
const LABEL_STYLE: CSSProperties = { fontSize: 14, fontWeight: 500, color: "var(--ink)" };

// The quiet line under a label that says what the field is for — the same face the
// settings rows and their diff columns use for their secondary text.
const HELP_STYLE: CSSProperties = { fontSize: 12, lineHeight: "18px", color: "var(--ink-2)" };

// The face the settings page's diff columns use to head each stack — smaller and
// quieter than a field label. Exported so a page adopting `Field` there passes the
// face it draws today instead of retyping it: as with the other hoisted values,
// the kit must not normalise it.
export const COLUMN_LABEL_STYLE: CSSProperties = { fontSize: 12, fontWeight: 600, color: "var(--ink-2)" };

export function Field(props: {
  // The id of the control this heading names. The page builds the id (`settings-…`,
  // `setup-…`) so its tests keep finding the control by the name they use today.
  // Without it the heading is a `<span>`, not a `<label>`: the diff columns head
  // their stacks with a span and have no single control to name, and a
  // `<label htmlFor=undefined>` points at nothing in the a11y tree.
  htmlFor?: string;
  // The field's name. Optional: a stack that carries no heading today (a setup
  // form's paired inputs under one shared heading, for instance) adopts the kit
  // without the kit inventing a heading for it.
  label?: ReactNode;
  help?: ReactNode;
  // Gap of the stack. The settings label block uses 6; the diff columns 4.
  gap?: number | string;
  // Override the label face, spread after it. Where a stack is headed by the diff
  // columns' face rather than a field label, pass COLUMN_LABEL_STYLE — otherwise
  // adopting the kit would restyle that heading, a visual change in a refactor.
  labelStyle?: CSSProperties;
  // Extra per-page overrides on the stack, spread last like FieldGrid and Table:
  // a settings row's label block carries `flex: "1 1 220px", maxWidth: 280` here.
  style?: CSSProperties;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div
      className={props.className}
      style={{ display: "flex", flexDirection: "column", gap: props.gap ?? 6, ...props.style }}
    >
      {props.label !== undefined &&
        (props.htmlFor !== undefined ? (
          <label htmlFor={props.htmlFor} style={{ ...LABEL_STYLE, ...props.labelStyle }}>
            {props.label}
          </label>
        ) : (
          <span style={{ ...LABEL_STYLE, ...props.labelStyle }}>{props.label}</span>
        ))}
      {props.help && <span style={HELP_STYLE}>{props.help}</span>}
      {props.children}
    </div>
  );
}
