// Smoke test for the SDK mock itself. Nothing else exercised this module —
// bundle.test.ts never imports it and no component test existed yet — so a
// broken import or a half-mocked context here could (and once did) leave the
// suite green on a dead path. Rendering a placeholder through
// <PluginTestProvider> covers the whole read path at once: the module loads,
// `usePluginContext` answers through a real context, the mock api client
// records what a component asked for, and the primitives render their markup.
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import * as sdkMock from "./sdk";
import {
  Notice,
  Panel,
  PluginTestProvider,
  get,
  pluginApiPath,
  usePluginContext,
} from "./sdk";

function Placeholder() {
  const ctx = usePluginContext();
  void ctx.api.get("/work-items");
  return <Panel title={ctx.displayName}>{ctx.user.username}</Panel>;
}

describe("the sdk mock", () => {
  it("fills the context and renders the primitives as plain markup", () => {
    get.mockResolvedValue({ items: [] });
    render(
      <PluginTestProvider>
        <Placeholder />
      </PluginTestProvider>,
    );
    const panel = screen.getByTestId("panel");
    expect(panel.textContent).toContain("GitHub");
    expect(panel.textContent).toContain("ops-dev");
    // The component's api.get went through the mock's client, and the helper
    // reads the path back out of it — the assertion a later component test makes.
    expect(get).toHaveBeenCalledWith("/work-items", undefined);
    expect(pluginApiPath(get)).toBe("/work-items");
    get.mockReset();
  });

  it("announces a Notice the way the console's does", () => {
    // The console's Notice (frontend/src/primitives/Notice.tsx) maps
    // info → role="status" and warn/err → role="alert", with "info" the default.
    // A mock that rendered these plain would let a banner pass while being
    // silent to a screen reader, so the mapping is asserted here — per variant.
    const { unmount } = render(<Notice>Quiet confirmation</Notice>);
    expect(screen.getByRole("status").textContent).toBe("Quiet confirmation");
    expect(screen.queryByRole("alert")).toBeNull();
    unmount();

    const warn = render(<Notice variant="warn">Recoverable</Notice>);
    expect(screen.getByRole("alert").textContent).toBe("Recoverable");
    expect(screen.queryByRole("status")).toBeNull();
    warn.unmount();

    render(<Notice variant="err">Failed</Notice>);
    expect(screen.getByRole("alert").textContent).toBe("Failed");
    expect(screen.queryByRole("status")).toBeNull();
  });

  it("exports no primitive the console does not register", async () => {
    // The mock's whole contract is that anything a component can render here it
    // can render in the console. A stand-in for a primitive the real SDK does not
    // export (a `StatusBadge`, once) renders happily here and is `undefined` at
    // runtime in the console — React's "element type is invalid" — so the parity
    // is asserted rather than trusted: every component the mock exports must be
    // exported by the real package too. Only the mock's own provider, which has
    // no console counterpart, is allowed past the check.
    const real = await vi.importActual<Record<string, unknown>>("@ainsel/plugin-sdk");
    const mockOnly = new Set(["PluginTestProvider"]);

    const components = Object.keys(sdkMock).filter(
      (name) => /^[A-Z]/.test(name) && !mockOnly.has(name),
    );
    // The check is only worth making if it has components to make it about.
    expect(components.length).toBeGreaterThan(0);
    for (const name of components) {
      expect(real[name], `${name} is not exported by @ainsel/plugin-sdk`).toBeDefined();
    }
  });

  it("refuses to answer usePluginContext outside the provider", () => {
    // The point of the provider is the clear failure: a component rendered
    // without it throws with a naming message rather than reading undefined.
    // React logs the render error to console.error; this test wants the throw,
    // not the noise.
    const spy = vi.spyOn(console, "error").mockImplementation(() => {});
    try {
      expect(() => render(<Placeholder />)).toThrow(/PluginTestProvider/);
    } finally {
      spy.mockRestore();
    }
  });
});
