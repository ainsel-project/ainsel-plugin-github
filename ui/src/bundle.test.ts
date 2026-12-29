// @vitest-environment node
//
// The tests a copier keeps: they assert the thing a plugin author gets wrong
// quietly. The build is what puts the UI on screen at all, so these build the
// real bundle first — with the same config `pnpm build` uses, so the two can
// never drift apart — and then read `dist/index.js`. Reading a dist that
// happens to exist instead would make `make test` fail on a clean checkout
// (dist/ is gitignored) and pass on a stale one (UI edits could not fail it).
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { afterAll, beforeAll, describe, expect, it } from "vitest";
import { build } from "vite";

const uiRoot = fileURLToPath(new URL("..", import.meta.url));
const distDir = join(uiRoot, "dist");
const bundlePath = join(distDir, "index.js");

beforeAll(async () => {
  // The `vite build` CLI runs with NODE_ENV=production (vite sets it when
  // unset), which is what makes the JSX transform use the production runtime
  // and keep `react/jsx-runtime` a bare external import. Vitest runs with
  // NODE_ENV=test, so set it for the duration of this build — otherwise the
  // test would build a different bundle than `pnpm build` ships.
  const prevNodeEnv = process.env.NODE_ENV;
  process.env.NODE_ENV = "production";
  try {
    await build({ root: uiRoot, logLevel: "silent" });
  } finally {
    if (prevNodeEnv === undefined) delete process.env.NODE_ENV;
    else process.env.NODE_ENV = prevNodeEnv;
  }
}, 120_000);

// `emptyOutDir` clears dist, so the tracked dist/.gitkeep is restored in
// afterAll exactly as the postbuild script does for `pnpm build`.
afterAll(() => {
  writeFileSync(join(distDir, ".gitkeep"), "");
});

function bundle(): string {
  return readFileSync(bundlePath, "utf8");
}

// The specifiers the console's import map answers (global-constraints): the
// bundle names them and never contains them. `react-dom/client` belongs with
// `react-dom` — a two-level path that is not declared external gets its own
// copy of the renderer, which is exactly the single-renderer rule breaking.
const consoleSpecifiers = [
  "react",
  "react-dom",
  "react-dom/client",
  "react/jsx-runtime",
  "@ainsel/plugin-sdk",
];

// The module specifiers of the built bundle: every `from "…"` it carries, plus
// a bare side-effect `import "…"`. What the bundle imports is the observable
// part of what it does not ship.
function importSpecifiers(source: string): string[] {
  const specifiers = [
    ...source.matchAll(/\bfrom\s*["']([^"']+)["']/g),
    ...source.matchAll(/\bimport\s*["']([^"']+)["']/g),
  ];
  return [...new Set(specifiers.map((match) => match[1]))];
}

// The component names the manifest resolves: every page's `component` and every
// slot's. They are read from the shipped manifest rather than written down a second
// time here, because the two disagreeing is exactly what this test is for — a page
// added to the manifest without an export is a blank screen with no error anywhere.
function manifestComponents(): string[] {
  const manifest = JSON.parse(
    readFileSync(join(uiRoot, "..", "ainsel-plugin.json"), "utf8"),
  ) as {
    ui?: { pages?: { component?: string }[]; slots?: Record<string, string> };
  };
  return [
    ...(manifest.ui?.pages ?? []).map((page) => page.component ?? ""),
    ...Object.values(manifest.ui?.slots ?? {}),
  ].filter((name) => name !== "");
}

// The provisioning UI, deleted from the bundle along with the routes behind it,
// and the panel that sat on the console's run pages. Neither a manifest entry nor a bundle
// export may carry one of these again.
const GONE_COMPONENTS = ["SetupPage", "Installs", "WebhooksPanel", "Capabilities", "PemField", "GitHubInvocationPanel"];

// The console loads the bundle with import maps and resolves each manifest page
// and slot by export name, so a missing export is a blank screen with no error
// anywhere the author would think to look.
function hasExport(code: string, name: string): boolean {
  const exportStar = new RegExp(`export\\s*\\{[^}]*\\b${name}\\b[^}]*\\}`);
  const exportDecl = new RegExp(`export\\s+(?:async\\s+)?(?:function|class|const|let|var)\\s+${name}\\b`);
  return exportStar.test(code) || exportDecl.test(code);
}

describe("the built bundle", () => {
  it("is built as a single ES file", () => {
    // One lib entry, `formats: ["es"]`: more files or another format and the
    // console's import-map resolution has nothing to load.
    expect(existsSync(bundlePath)).toBe(true);
  });

  it("exports every page and slot component the manifest names, and nothing that is gone", () => {
    // A rename in the bundle that the manifest does not know about is a page
    // that renders nothing. The names come from the manifest itself, and the
    // count is checked so a manifest whose names went missing cannot make the
    // loop below vacuous: Live, Issues & PRs and Settings.
    const components = manifestComponents().filter((name) => !GONE_COMPONENTS.includes(name));
    expect(components.length).toBeGreaterThanOrEqual(3);
    for (const name of components) {
      expect(hasExport(bundle(), name)).toBe(true);
    }
    expect(hasExport(bundle(), "NotFoundPage")).toBe(true);
    // The provisioning UI is gone with the routes behind it, and the manifest
    // no longer names it either: a page the manifest lists must be a page the
    // bundle exports, so a gone name reappearing in the manifest is a failure
    // here, not a skip.
    for (const gone of GONE_COMPONENTS) {
      expect(manifestComponents()).not.toContain(gone);
      expect(hasExport(bundle(), gone)).toBe(false);
    }
  });

  it("keeps react and react/jsx-runtime as bare external imports", () => {
    // The console provides React; shipping a second copy would break the
    // single-renderer rule, so the bundle must only import them, never contain
    // them (the bundled-copy check below pins the other half).
    //
    // `react/jsx-runtime` is the one JSX always imports; a bare `react` import joins
    // it as soon as a component uses a hook — which every page and panel here does.
    // Both shapes are only ever allowed as specifiers the console's import map
    // answers, which the check on the bundle's import specifiers pins.
    const source = bundle();
    expect(source).toMatch(/\bimport\b[^;]*from\s*["']react["']/);
    expect(source).toMatch(/\bimport\b[^;]*from\s*["']react\/jsx-runtime["']/);
  });

  it("imports the sdk as a bare specifier", () => {
    // The console provides the SDK, and hands the plugin its own copy — the one
    // whose host primitives are registered and whose context the console fills.
    // A relative or bundled path would be a second SDK with an empty context.
    const source = bundle();
    expect(source).toMatch(/\bimport\b[^;]*from\s*["']@ainsel\/plugin-sdk["']/);
  });

  it("names no console module beyond the five the import map answers", () => {
    // A subpath of one of them (`react-dom/server`, `@ainsel/plugin-sdk/…`) is a
    // module the console's import map has no entry for, so it would load a second
    // copy of the renderer instead of the shared one.
    for (const specifier of importSpecifiers(bundle())) {
      expect(consoleSpecifiers).toContain(specifier);
    }
  });

  it("contains no bundled copy of any of the five", () => {
    // Markers of the modules' own source: production-bundle filenames, React's
    // private internals objects, the renderer entry the console calls, and the
    // two messages the SDK throws when it is used without the console — the
    // strings a bundled SDK would carry with it.
    //
    // This is the half the import checks cannot reach: a bundle that carries a
    // copy can still name the specifier in a comment, and minification is off.
    const source = bundle();
    expect(source).not.toContain("react.production");
    expect(source).not.toContain("react-dom.production");
    expect(source).not.toContain("__CLIENT_INTERNALS_DO_NOT_USE");
    expect(source).not.toContain("__SECRET_INTERNALS");
    expect(source).not.toContain("createRoot");
    expect(source).not.toContain("must be used inside a plugin page or slot");
    expect(source).not.toContain("host primitives not registered");
  });

  it("is ES modules, not CommonJS", () => {
    // An ES module has no exports/require object.
    const source = bundle();
    expect(source).not.toMatch(/\bexports\./);
    expect(source).not.toMatch(/\brequire\(/);
  });

  it("has no default export the console cannot resolve", () => {
    // Vite's library build can leave a default export that the console will
    // never resolve by name; only the manifest's component and slot names
    // should be exported.
    expect(bundle()).not.toMatch(/export\s+default\b/);
  });

  it("carries the plugin's own classes, prefixed", () => {
    // A class that a console ships (panel, notice-err) is the console's to
    // name; the plugin's own go under a prefix so they cannot collide.
    const source = bundle();
    expect(source).toContain("github-");
    expect(source).not.toMatch(/className:"panel"/);
    expect(source).not.toMatch(/className:"notice-err"/);
  });

  it("has no hardcoded mount prefix", () => {
    // The console owns the mount path; the components must not repeat it.
    //
    // The api client the console hands a component is already bound to the
    // plugin's mount, so a component asks for a path relative to it and never
    // spells the prefix out. Nothing that should hold a path does — so the
    // only thing that can cross this line is the plugin id, as a context value
    // or an assertion. Asserting on that would fail on a plugin that mentions
    // its own id in prose; the prefix is the part that must never appear.
    expect(bundle()).not.toContain("/api/v1/plugins/");
  });

  it("styles nothing that has no state to distinguish", () => {
    // The console themes everything the plugin renders, so the bundle carries
    // no colour of its own — and no colour keyword, since `background: white`
    // is a colour too. (A plugin that needs its own styles ships them as
    // prefixed classes.)
    const source = bundle();
    expect(source).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
    expect(source).not.toMatch(
      /\b(background|color|border-color|fill|stroke)\s*:\s*(?:white|black|red|green|blue|gray|grey|yellow|purple|orange|pink)\b/,
    );
    // Anything in the hsl()/hwb()/lab()/rgb() family is a colour the console
    // does not control, including a css template string that spells the
    // function out.
    expect(source).not.toMatch(/\b(?:hsl|hwb|lab|lch|oklab|oklch|rgb|rgba)\(/);
  });
});
