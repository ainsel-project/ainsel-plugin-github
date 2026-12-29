// Unknown routes render the not-found message. The UI ships no client-side
// router — the console resolves plugin pages from the static manifest, so a
// route the manifest does not name (an old /setup bookmark, a page whose
// component was dropped) never reaches a page component. NotFoundPage is the
// page unknown routes fall back to, and this test pins its text: a bookmark
// like /p/github/setup reads as "page not found", not a blank screen.
/** @vitest-environment jsdom */
import { afterEach, describe, expect, it } from "vitest";
import { cleanup, render, screen } from "@testing-library/react";
import { NotFoundPage } from "./NotFoundPage";
import { isAllowedClass } from "./testing/sdk";

afterEach(cleanup);

describe("NotFoundPage", () => {
  it("an unknown route reads as page not found", () => {
    render(<NotFoundPage />);
    expect(screen.getByText(/page not found/i)).toBeDefined();
  });

  it("links back to the plugin's own pages", () => {
    render(<NotFoundPage />);
    const link = screen.getByRole("link", { name: /issues & prs/i });
    expect(link.getAttribute("href")).toContain("work");
  });

  it("emits only plugin or console layout classes", () => {
    const { container } = render(<NotFoundPage />);
    expect(container.querySelector(".stack")).not.toBeNull();
    expect(container.querySelector(".text-link")).not.toBeNull();
    const emitted = [...container.querySelectorAll("[class]")].flatMap((element) => [...element.classList]);
    expect(emitted.length).toBeGreaterThan(0);
    for (const cls of emitted) {
      expect(isAllowedClass(cls)).toBe(true);
    }
  });
});
