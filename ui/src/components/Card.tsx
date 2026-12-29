// A titled block on the page's paper: head with its title and one-line
// description over the body. The styles are the settings page's section card
// verbatim (background, border, radius, head padding, title and description
// faces); the wizard steps' bordered lists are the same box without the head.
import type { CSSProperties, ReactNode } from "react";

const CARD_STYLE: CSSProperties = {
  background: "var(--paper)",
  border: "1px solid var(--rule-soft)",
  borderRadius: "var(--radius)",
  overflow: "hidden",
};

const HEAD_STYLE: CSSProperties = { padding: "16px 20px", borderBottom: "1px solid var(--hair)" };

const TITLE_STYLE: CSSProperties = { margin: 0, fontSize: 15, fontWeight: 600 };

// The description under the title: exactly one paragraph, in its own <p>. A page
// whose head carries more than one quiet paragraph (the resources card has two, at
// different margins and a 640px measure) cannot put them here — a <p> nested in
// this one would inherit this margin — so it keeps its own head markup.
const DESC_STYLE: CSSProperties = { margin: "2px 0 0", fontSize: 13, color: "var(--ink-2)" };

export function Card(props: {
  title?: ReactNode;
  description?: ReactNode;
  className?: string;
  children: ReactNode;
}) {
  const { title, description } = props;
  return (
    <section className={props.className} style={CARD_STYLE}>
      {(title || description) && (
        <div style={HEAD_STYLE}>
          {title && <h3 style={TITLE_STYLE}>{title}</h3>}
          {description && <p style={DESC_STYLE}>{description}</p>}
        </div>
      )}
      {props.children}
    </section>
  );
}
