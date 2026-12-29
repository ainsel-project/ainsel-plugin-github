// Stand-in for the console's copy of `@ainsel/plugin-sdk`, installed from npm
// for the types but never run here. What it stands in for, and how far, is
// worth naming:
//
// The real `usePluginContext` reads the context the console puts around a
// plugin page or slot, and the real primitives render the components the console
// registers with `registerHost` at startup. A component test has neither, so
// this module answers for both: it hands back a context whose `api` is a mock
// the test decides the answers of, and it renders the primitives as plain
// markup. Each mock takes exactly the props its console counterpart takes — a
// component passing a prop the console ignores (a `className` on `Notice`,
// say) fails here rather than in production — and reproduces the `role` the
// real `Notice` sets, because that one is observable to tests and screen
// readers alike. The mocks carry no classes of their own even where the real
// primitives do (`panel`, `notice-err`): those classes are the console's to
// name, and leaving them out keeps an assertion about the classes a component
// emits testing that component and nothing else.
//
// The `data-testid` and `data-variant` attributes below are the mock's own
// hooks for finding a rendered primitive and reading its variant; the real
// primitives carry neither. That the mock stands in for no primitive the console
// does not register is asserted, not trusted — see the parity test in sdk.test.tsx.
import { vi, type Mock } from "vitest";
import { createContext, useContext, useMemo } from "react";
import type { CSSProperties, ReactNode } from "react";
import type { HttpClient, PluginContextValue } from "@ainsel/plugin-sdk";

// The plugin's own API, as a mock every test answers for itself. What the
// backend replies — body and status alike — is what a component has to react
// to, so tests decide it case by case rather than through one canned answer.
export const get = vi.fn<
  (path: string, init?: { query?: Record<string, string> }) => Promise<unknown>
>();

// The same for the writes: the wizard's plan and apply are POSTs, and a test
// has to see the body a component built, not just the path — so `post` is
// exported rather than left an anonymous vi.fn() on the client. `put` is the
// settings page's half: a batch of edits whose shape is the whole contract, and
// so is read back the same way.
export const post = vi.fn<(path: string, body?: unknown) => Promise<unknown>>();
export const put = vi.fn<(path: string, body?: unknown) => Promise<unknown>>();

// api is the client the console binds to `/api/v1/plugins/github/api`, so a
// component asking for a path asks the same thing the console would send to
// this plugin's own backend, not the hub. The binding lives in the console, and
// a component test has no console — so the mock spells the mount out in the
// path it reports, and `pluginApiPath` reads it back.
const api: HttpClient = {
  get: ((path: string, init?: unknown) =>
    get(path, init as { query?: Record<string, string> })) as HttpClient["get"],
  post: ((path: string, body?: unknown) => post(path, body)) as HttpClient["post"],
  put: ((path: string, body?: unknown) => put(path, body)) as HttpClient["put"],
  patch: vi.fn(),
  delete: vi.fn(),
};

// The plugin context is a real provider over a mocked value rather than a mock
// function returning a literal: a component test that renders the component
// under test inside `<PluginTestProvider>` gets the same context read path
// (`usePluginContext` over `useContext`) it will have in the console. Only the
// value is faked.
const PluginContext = createContext<MockPluginContextValue | null>(null);

// What the provider puts in the context: the real `PluginContextValue` the
// console fills — so a component type-checks against what the console really
// gives it — plus the two entries a test reads that the console's context
// (SDK 1.1) does not carry: the manifest's display name, and the `confirm` a
// wizard asks the user through. They live on the mock's value only: a
// component must not read either from `usePluginContext()` against the real
// types until the console's SDK puts them there.
export type MockPluginContextValue = PluginContextValue & {
  displayName: string;
  confirm: Mock<(message?: string) => Promise<boolean>>;
};

export function usePluginContext(): MockPluginContextValue {
  const ctx = useContext(PluginContext);
  if (!ctx) {
    throw new Error("usePluginContext: no PluginTestProvider — render inside <PluginTestProvider>");
  }
  return ctx;
}

// The caller as the hub resolved it, mutable so a test can shape it (an admin
// flips `isAdmin` and fills `groups`) before rendering and reset it in
// beforeEach. The settings page reads who the caller is off the context — the
// context is where the picker's choices come from too — so the caller rides in
// on this object, mutated between renders, rather than as a fresh literal.
export const user = {
  sub: "u-1",
  username: "ops-dev",
  isAdmin: false,
  groups: [] as { id: string; name: string; role: string }[],
};

export interface PluginTestProviderProps {
  displayName?: string;
  user?: PluginContextValue["user"];
  children: ReactNode;
}

export function PluginTestProvider({ displayName, user: caller, children }: PluginTestProviderProps) {
  const value = useMemo<MockPluginContextValue>(
    () => ({
      pluginId: "github",
      user: caller ?? user,
      hub: api,
      api,
      navigate: () => {},
      theme: "light",
      displayName: displayName ?? "GitHub",
      confirm: vi.fn<(message?: string) => Promise<boolean>>(async () => true),
    }),
    [displayName, caller],
  );
  return <PluginContext.Provider value={value}>{children}</PluginContext.Provider>;
}

// The mock's one failure mode is that it accepts what the real one would reject,
// so the props here are checked as strictly as the console's are: see
// checkProps.
export function checkProps(where: string, props: Record<string, unknown>, allowed: string[]) {
  for (const key of Object.keys(props)) {
    if (!allowed.includes(key)) {
      throw new Error(`${where}: unexpected prop ${key} — the console's primitive ignores it`);
    }
  }
}

// The other half of the same rule: a prop the console's primitive needs and the
// component does not pass is as wrong as one it passes by mistake. Without this
// the mock fails where the primitive would have failed — inside a `.map` over an
// undefined `columns` — and the test says nothing about which prop was missing.
function requireProps(
  name: string,
  props: object,
  required: readonly string[],
): void {
  const missing = required.filter(
    (prop) => (props as Record<string, unknown>)[prop] === undefined,
  );
  if (missing.length > 0) {
    throw new Error(`${name} needs ${missing.join(", ")} — the console's primitive has no default for it`);
  }
}

export function Panel(
  props: { title?: string; right?: ReactNode; children?: ReactNode; className?: string },
) {
  checkProps("Panel", props, ["title", "right", "children", "className"]);
  return (
    <section data-testid="panel" className={props.className}>
      {props.title !== undefined && <h3>{props.title}</h3>}
      {props.right}
      {props.children}
    </section>
  );
}

// The console's Notice declares `NoticeVariant = "info" | "warn" | "err"` — there
// is no "ok" — and maps each to a role, `{ info: "status", warn: "alert",
// err: "alert" }`, with "info" as the default. Both halves are reproduced here
// because both are observable: a component asking for `variant="ok"` gets no role
// at all from the real primitive (and a `notice-ok` class no stylesheet defines),
// so the mock must refuse it; and a warn/err banner the mock rendered plain would
// let a test pass on an announcement no screen reader makes.
const NOTICE_ROLE: Record<"info" | "warn" | "err", "status" | "alert"> = {
  info: "status",
  warn: "alert",
  err: "alert",
};

export function Notice(props: { variant?: "info" | "warn" | "err"; children?: ReactNode }) {
  checkProps("Notice", props, ["variant", "children"]);
  const variant = props.variant ?? "info";
  return (
    <div data-testid="notice" data-variant={variant} role={NOTICE_ROLE[variant]}>
      {props.children}
    </div>
  );
}

// The console's Button is a <button> with the host's own classes plus a variant,
// a size and a type; every other button attribute passes through, so the mock
// takes the ones a plugin actually sets and passes `disabled` through — a
// wizard step whose Next is disabled must render disabled here too, because a
// disabled button swallows the click and a test that ignores that would pass.
export function Button(
  props: {
    children?: ReactNode;
    onClick?: () => void;
    disabled?: boolean;
    variant?: "default" | "primary" | "danger" | "ghost";
    size?: "md" | "sm";
    type?: "button" | "submit" | "reset";
    className?: string;
  },
) {
  checkProps("Button", props, [
    "children",
    "onClick",
    "disabled",
    "variant",
    "size",
    "type",
    "className",
  ]);
  return (
    <button
      type={props.type ?? "button"}
      onClick={props.onClick}
      disabled={props.disabled}
      className={props.className}
      data-testid="button"
    >
      {props.children}
    </button>
  );
}

// The console's Field takes a `label` and the `htmlFor` pointing at the control
// inside it, plus an optional `error` and `hint` — and no className, which the
// real one would silently drop. It renders a real <label htmlFor>, so a test can
// find the control by its accessible name.
export function Field(
  props: {
    label: string;
    htmlFor: string;
    error?: string;
    hint?: ReactNode;
    children?: ReactNode;
  },
) {
  checkProps("Field", props, ["label", "htmlFor", "error", "hint", "children"]);
  return (
    <div data-testid="field">
      <label htmlFor={props.htmlFor}>{props.label}</label>
      {props.children}
      {props.hint}
      {props.error !== undefined && <div data-testid="field-error">{props.error}</div>}
    </div>
  );
}

// The console's Input is a forwarded <input> — the whole of
// `InputHTMLAttributes<HTMLInputElement>` — so the mock names the ones a plugin
// sets rather than pretending to type the rest.
export function Input(
  props: {
    id?: string;
    value?: string;
    onChange?: (event: { target: { value: string } }) => void;
    placeholder?: string;
    type?: string;
    readOnly?: boolean;
    disabled?: boolean;
    className?: string;
    style?: CSSProperties;
  },
) {
  checkProps("Input", props, [
    "id",
    "value",
    "onChange",
    "placeholder",
    "type",
    "readOnly",
    "disabled",
    "className",
    "style",
  ]);
  return (
    <input
      id={props.id}
      type={props.type ?? "text"}
      value={props.value}
      placeholder={props.placeholder}
      readOnly={props.readOnly}
      disabled={props.disabled}
      className={props.className}
      style={props.style}
      onChange={(event) => props.onChange?.({ target: { value: event.target.value } })}
      data-testid="input"
    />
  );
}

// The console's Textarea is a forwarded <textarea> — the whole of
// TextareaHTMLAttributes<HTMLTextAreaElement>, with `rows` defaulting to 6 —
// so the mock names the ones a plugin sets, the same way the Input mock does.
export function Textarea(
  props: {
    id?: string;
    value?: string;
    onChange?: (event: { target: { value: string } }) => void;
    placeholder?: string;
    rows?: number;
    readOnly?: boolean;
    disabled?: boolean;
    className?: string;
    style?: CSSProperties;
  },
) {
  checkProps("Textarea", props, [
    "id",
    "value",
    "onChange",
    "placeholder",
    "rows",
    "readOnly",
    "disabled",
    "className",
    "style",
  ]);
  return (
    <textarea
      id={props.id}
      value={props.value}
      placeholder={props.placeholder}
      rows={props.rows}
      readOnly={props.readOnly}
      disabled={props.disabled}
      className={props.className}
      style={props.style}
      onChange={(event) => props.onChange?.({ target: { value: event.target.value } })}
      data-testid="textarea"
    />
  );
}

// The console's Select is not a <select> with <option> children: it takes an
// `options` array of {value, label} and calls back with the chosen value, not an
// event. Getting that wrong is the mistake this mock exists to catch — a
// component passing `children` here renders nothing at all in the console.
export function Select(
  props: {
    id?: string;
    value: string;
    onChange: (next: string) => void;
    options: readonly { value: string; label: string }[];
    emptyLabel?: string;
    size?: "md" | "sm";
    disabled?: boolean;
    className?: string;
    "aria-label"?: string;
  },
) {
  checkProps("Select", props, [
    "id",
    "value",
    "onChange",
    "options",
    "emptyLabel",
    "size",
    "disabled",
    "className",
    "aria-label",
  ]);
  return (
    <select
      id={props.id}
      value={props.value}
      disabled={props.disabled}
      className={props.className}
      aria-label={props["aria-label"]}
      onChange={(event) => props.onChange(event.target.value)}
      data-testid="select"
    >
      {props.emptyLabel !== undefined && <option value="">{props.emptyLabel}</option>}
      {props.options.map((option) => (
        <option key={option.value} value={option.value}>
          {option.label}
        </option>
      ))}
    </select>
  );
}

// The console's Tag is a styled span carrying a variant — "default", "ok",
// "warn", "err", "stale" — and a test that needs the text inside it finds it by
// assertion, not by class. The variant is carried because it is observable: a
// component asking for a variant the real primitive does not define gets a plain
// tag, and the mock must not let that pass quietly.
type TagProps = {
  children: ReactNode;
  variant?: "default" | "ok" | "warn" | "err" | "stale";
  solid?: boolean;
  className?: string;
};

// Tabs mirrors the console's primitive, which renders the tab buttons and *nothing
// else* — the panel belongs to the caller, chosen by the value it passes in. A
// stand-in that took children would let a screen ship with three forms stacked under
// three buttons that switch nothing: every field on screen would belong to the wrong
// role, and the panel for the role being looked at would be nowhere.
//
// `label` is what the console puts in the button as its children, so a node there
// renders rather than being dropped. The console's own type asks for a string, which
// is what a plain tab still passes.
type Tab = { value: string; label: ReactNode };

export function Tabs(props: {
  value: string;
  onChange: (next: string) => void;
  tabs: readonly Tab[];
  "aria-label"?: string;
}) {
  checkProps("Tabs", props, ["value", "onChange", "tabs", "aria-label"]);
  requireProps("Tabs", props, ["value", "onChange", "tabs"]);
  const { value, onChange, tabs } = props;
  if (!Array.isArray(tabs)) {
    throw new Error("Tabs: tabs must be an array of { value, label }");
  }
  return (
    <div role="tablist" aria-label={props["aria-label"]} data-testid="tabs">
      {tabs.map((tab) => (
        <button
          key={tab.value}
          type="button"
          role="tab"
          aria-selected={tab.value === value}
          onClick={() => onChange(tab.value)}
        >
          {tab.label}
        </button>
      ))}
    </div>
  );
}

export function Tag(props: TagProps) {
  checkProps("Tag", props, ["children", "variant", "solid", "className"]);
  const { children, variant = "default", className } = props;
  return (
    <span data-testid="tag" data-variant={variant} className={className}>
      {children}
    </span>
  );
}

// RegisterTable mirrors the console's primitive (SDK 1.1 exports it from
// primitives.js, and the parity test in sdk.test.tsx asserts the mock stands in
// for no primitive the console does not register): the rows and columns come in
// as data and the primitive builds the table. It took children here, which the
// real one ignores completely — a table built out of `<div>` children rendered a
// header row with no columns and no rows, so a table that was invisible in the
// console would still pass every test here.
type Column<T> = {
  key: string;
  header: ReactNode;
  cell: (row: T) => ReactNode;
  width?: string | number;
  align?: "left" | "right" | "center";
  sortable?: boolean;
};

type RegisterTableProps<T> = {
  rows: readonly T[];
  columns: readonly Column<T>[];
  rowKey: (row: T) => string;
  emptyLabel?: ReactNode;
  rowClassName?: (row: T) => string | undefined;
  withRowNumbers?: boolean;
};

export function RegisterTable<T>(props: RegisterTableProps<T>) {
  checkProps("RegisterTable", props, [
    "rows",
    "columns",
    "rowKey",
    "emptyLabel",
    "rowClassName",
    "withRowNumbers",
  ]);
  requireProps("RegisterTable", props, ["rows", "columns", "rowKey"]);
  const { rows, columns, rowKey, emptyLabel, rowClassName, withRowNumbers = true } = props;
  if (rows.length === 0 && emptyLabel !== undefined) {
    return <div data-testid="register-table-empty">{emptyLabel}</div>;
  }
  return (
    <table data-testid="register-table">
      <thead>
        <tr>
          {withRowNumbers ? <th>#</th> : null}
          {columns.map((col) => (
            <th key={col.key}>{col.header}</th>
          ))}
        </tr>
      </thead>
      <tbody>
        {rows.map((row, idx) => (
          <tr key={rowKey(row)} className={rowClassName?.(row)}>
            {withRowNumbers ? <td>{String(idx + 1).padStart(2, "0")}</td> : null}
            {columns.map((col) => (
              <td key={col.key}>{col.cell(row)}</td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  );
}

// `confirm` is a mock's addition to the context value (see
// MockPluginContextValue), kept on the value rather than as a standalone
// export so the read path a component test takes is the context read. A test
// that needs to say "the user declined" sets it: `installConfirm(ctx, false)`.
export function installConfirm(value: MockPluginContextValue, confirmed: boolean) {
  value.confirm.mockResolvedValue(confirmed);
}

// pluginApiPath extracts the mount-relative path from a path passed to the mock
// api client, so a test can assert which endpoint a component asked for even
// though the mount prefix itself lives in the console. It takes any of the
// path-first mocks, get or post alike.
export function pluginApiPath(
  pathMock: { mock: { calls: unknown[][] } },
  callIndex = 0,
): string {
  const call = pathMock.mock.calls[callIndex];
  if (!call) throw new Error(`api has no call #${callIndex}`);
  return call[0] as string;
}

// The layout classes the console publishes for plugin pages (the console's
// docs/writing-a-plugin.md, "CSS"): the one set of unprefixed classes a page may emit.
const CONSOLE_LAYOUT = new Set([
  "stack",
  "cluster",
  "card-grid",
  "gap-xs",
  "gap-sm",
  "gap-lg",
  "between",
  "end",
  "top",
  "stretch",
  "measure",
  "self-start",
  "flush",
  "grow",
  "wide",
  "text-link",
  "text-muted",
  "text-soft",
  "text-sm",
  "text-mono",
  "text-strong",
  "text-break",
]);

// Whether `cls` may sit on the console's DOM: this plugin's own `github-` classes or a
// published console layout class.
export function isAllowedClass(cls: string): boolean {
  return cls.startsWith("github-") || CONSOLE_LAYOUT.has(cls);
}
