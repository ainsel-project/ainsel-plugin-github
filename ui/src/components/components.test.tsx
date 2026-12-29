/** @vitest-environment jsdom */
// The kit's own tests. The pages' tests keep asserting the DOM the kit will
// render once they adopt it; these assert the kit's contract on its own — the
// markup shape the pages will compose around, and the hoisted style values,
// which are the whole point of the kit and must not drift.
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { Card, COLUMN_LABEL_STYLE, Field, FieldGrid, Table } from "./index";

afterEach(cleanup);

describe("Field", () => {
  it("stacks label, help and control with the settings row's faces", () => {
    render(
      <Field htmlFor="ctrl" label="Model" help="What the role runs on.">
        <input id="ctrl" />
      </Field>,
    );
    const field = screen.getByLabelText("Model");
    expect(field).toBe(screen.getByRole("textbox"));

    const stack = field.parentElement as HTMLElement;
    expect(stack.style.display).toBe("flex");
    expect(stack.style.flexDirection).toBe("column");
    expect(stack.style.gap).toBe("6px");

    const label = screen.getByText("Model");
    expect(label.getAttribute("for")).toBe("ctrl");
    expect(label.style.fontSize).toBe("14px");
    expect(label.style.fontWeight).toBe("500");
    expect(label.style.color).toBe("var(--ink)");

    const help = screen.getByText("What the role runs on.");
    expect(help.style.fontSize).toBe("12px");
    expect(help.style.lineHeight).toBe("18px");
    expect(help.style.color).toBe("var(--ink-2)");
  });

  it("leaves the help line out when there is none, and takes a gap override", () => {
    render(
      <Field label="Persona" gap={4}>
        <span>the document</span>
      </Field>,
    );
    const stack = (screen.getByText("Persona").parentElement as HTMLElement)!;
    expect(stack.style.gap).toBe("4px");
    expect(stack.children).toHaveLength(2);
  });

  it("takes the diff columns' label face without restyling the settings-row default", () => {
    render(
      <Field label="Before" gap={4} labelStyle={COLUMN_LABEL_STYLE}>
        <span>value</span>
      </Field>,
    );
    const heading = screen.getByText("Before");
    expect(heading.style.fontSize).toBe("12px");
    expect(heading.style.fontWeight).toBe("600");
    expect(heading.style.color).toBe("var(--ink-2)");

    // The default face is untouched for a field that passes no labelStyle.
    render(
      <Field label="Model">
        <span>value</span>
      </Field>,
    );
    expect(screen.getByText("Model").style.fontSize).toBe("14px");
  });

  it("names the control with a <label> only when there is a control to name", () => {
    render(
      <Field label="Your version" gap={4}>
        <span>value</span>
      </Field>,
    );
    // The diff columns head their stacks with a span; no htmlFor means no
    // dangling <label> pointing at nothing.
    expect(screen.getByText("Your version").tagName).toBe("SPAN");

    render(
      <Field htmlFor="ctrl2" label="Model">
        <input id="ctrl2" />
      </Field>,
    );
    expect(screen.getByLabelText("Model").tagName).toBe("INPUT");
    expect(screen.getByText("Model").tagName).toBe("LABEL");
  });

  it("renders no heading at all when the stack has none", () => {
    render(
      <Field>
        <input aria-label="pair" />
      </Field>,
    );
    const stack = (screen.getByLabelText("pair").parentElement as HTMLElement)!;
    expect(stack.children).toHaveLength(1);
  });

  it("spreads a page's own stack styles last, like FieldGrid and Table", () => {
    render(
      <Field label="Model" style={{ flex: "1 1 220px", maxWidth: 280 }}>
        <span>value</span>
      </Field>,
    );
    const stack = screen.getByText("Model").parentElement as HTMLElement;
    expect(stack.style.flex).toBe("1 1 220px");
    expect(stack.style.maxWidth).toBe("280px");
    // The kit's own stack face still stands under the override.
    expect(stack.style.display).toBe("flex");
  });
});

describe("FieldGrid", () => {
  it("repeats auto-fit columns off the page's floor and gap", () => {
    render(
      <FieldGrid min={170} gap={12} className="github-live-stats">
        <span>a</span>
      </FieldGrid>,
    );
    const grid = document.querySelector(".github-live-stats") as HTMLElement;
    expect(grid.style.display).toBe("grid");
    expect(grid.style.gridTemplateColumns).toBe("repeat(auto-fit, minmax(170px, 1fr))");
    expect(grid.style.gap).toBe("12px");
  });

  it("lets the page add its own overrides after the grid", () => {
    render(
      <FieldGrid min={260} gap="16px 20px" style={{ minWidth: 0 }}>
        <span>a</span>
      </FieldGrid>,
    );
    const grid = document.querySelector('[style*="auto-fit"]') as HTMLElement;
    expect(grid.style.gap).toBe("16px 20px");
    expect(grid.style.minWidth).toBe("0px");
  });
});

describe("Card", () => {
  it("draws the settings section card: bordered paper with a headed body", () => {
    render(
      <Card title="Runtime" description="Where the role runs.">
        <span>rows</span>
      </Card>,
    );
    const card = screen.getByText("rows").closest("section") as HTMLElement;
    expect(card.style.background).toBe("var(--paper)");
    expect(card.style.border).toBe("1px solid var(--rule-soft)");
    expect(card.style.borderRadius).toBe("var(--radius)");
    expect(card.style.overflow).toBe("hidden");

    const head = screen.getByText("Runtime").parentElement as HTMLElement;
    expect(head.tagName).toBe("DIV");
    expect(head.style.padding).toBe("16px 20px");
    expect(head.style.borderBottom).toBe("1px solid var(--hair)");
    expect(screen.getByText("Runtime").tagName).toBe("H3");
    expect(screen.getByText("Runtime").style.fontWeight).toBe("600");
    const desc = screen.getByText("Where the role runs.");
    expect(desc.tagName).toBe("P");
    expect(desc.style.fontSize).toBe("13px");
    expect(desc.style.color).toBe("var(--ink-2)");
  });

  it("omits the head entirely without a title or description", () => {
    render(
      <Card>
        <span>body only</span>
      </Card>,
    );
    const card = screen.getByText("body only").closest("section") as HTMLElement;
    expect(card.children).toHaveLength(1);
  });
});

describe("Table", () => {
  it("frames children in the scroll pair with the page's floor width", () => {
    render(
      <Table minWidth={1040}>
        <span>wide</span>
      </Table>,
    );
    const scroller = screen.getByText("wide").parentElement?.parentElement as HTMLElement;
    expect(scroller.style.overflowX).toBe("auto");
    const floor = screen.getByText("wide").parentElement as HTMLElement;
    expect(floor.style.minWidth).toBe("1040px");
  });

  it("keeps a floorless table directly in the scroller, with the page's class and click", () => {
    const onClick = vi.fn();
    render(
      <Table className="github-work-table" onClick={onClick}>
        <span>rows</span>
      </Table>,
    );
    const scroller = screen.getByText("rows").parentElement as HTMLElement;
    expect(scroller.className).toBe("github-work-table");
    expect(scroller.style.overflowX).toBe("auto");
    // The click the work row relies on: it must land on the scroller and fire.
    fireEvent.click(scroller);
    expect(onClick).toHaveBeenCalledTimes(1);
  });

  it("lets the page add its own scroller overrides after the frame", () => {
    render(
      <Table style={{ marginTop: 12 }}>
        <span>rows</span>
      </Table>,
    );
    const scroller = screen.getByText("rows").parentElement as HTMLElement;
    // Live's second table stacks under the first with `marginTop: 12`.
    expect(scroller.style.marginTop).toBe("12px");
    // The kit's own frame still stands under the override.
    expect(scroller.style.overflowX).toBe("auto");
  });
});
