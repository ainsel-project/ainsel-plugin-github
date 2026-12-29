// The admin's settings page: the observed-groups list. The fixtures are the API's
// own shape — GET /observe answers with the stored names, PUT sends the whole
// list — because the page renders what the answer says. The caller's groups ride
// in on the plugin context (the hub resolved them for this caller), which is
// where the add-picker draws its choices, and the free-text field is the
// fallback when the context lists none.
/** @vitest-environment jsdom */
import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { SettingsPage } from "./SettingsPage";
import { get, isAllowedClass, put, PluginTestProvider, user } from "./testing/sdk";
import { httpError } from "./testing/errors";

const OBSERVED = ["github-ai", "github-apps"];

// The groups the hub lists for the caller, as they ride on the context.
const CALLER_GROUPS = [
  { id: "g-1", name: "github-ai", role: "member" },
  { id: "g-2", name: "github-apps", role: "member" },
  { id: "g-3", name: "github-gaming", role: "member" },
];

beforeEach(() => {
  get.mockReset();
  put.mockReset();
  user.isAdmin = true;
  user.username = "ops-admin";
  user.groups = [...CALLER_GROUPS];
});

afterEach(() => {
  cleanup();
});

// The console frames every page in the plugin context, so the page is rendered
// through the mock's provider — which reads the same mutable `user` the test
// shapes.
function renderSettings() {
  return render(
    <PluginTestProvider>
      <SettingsPage />
    </PluginTestProvider>,
  );
}

function observes(groups: string[]): void {
  get.mockResolvedValue({ groups });
}

describe("SettingsPage", () => {
  it("lists the observed groups", async () => {
    observes(OBSERVED);
    renderSettings();

    expect(await screen.findByText("github-ai")).toBeDefined();
    expect(screen.getByText("github-apps")).toBeDefined();
    expect(get).toHaveBeenCalledWith("/observe", undefined);
  });

  it("emits only plugin or console layout classes", async () => {
    observes(OBSERVED);
    const { container } = renderSettings();
    await screen.findByText("github-ai");

    expect(container.querySelector(".stack")).not.toBeNull();
    const emitted = [...container.querySelectorAll("[class]")].flatMap((element) => [...element.classList]);
    expect(emitted.length).toBeGreaterThan(0);
    for (const cls of emitted) {
      expect(isAllowedClass(cls)).toBe(true);
    }
  });

  it("says so when no group is observed yet", async () => {
    observes([]);
    renderSettings();

    expect(await screen.findByText(/no groups are observed yet/i)).toBeDefined();
  });

  it("adds a group the hub lists for the caller, removes a group, and Save sends the full list", async () => {
    observes(OBSERVED);
    put.mockResolvedValue({ groups: ["github-apps", "github-gaming"], warnings: [] });
    renderSettings();
    await screen.findByText("github-apps");

    // Add: pick a group the hub lists for the caller, then add it to the draft.
    const picker = screen.getByRole("combobox", { name: /group/i });
    await userEvent.selectOptions(picker, "github-gaming");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    expect(screen.getByText("github-gaming")).toBeDefined();

    // Remove: the draft drops it again.
    await userEvent.click(screen.getByRole("button", { name: /remove github-ai/i }));
    // Gone from the draft: the row and its remove button (the add-picker may still
    // list it — it is not observed, so it stays a choice).
    expect(screen.queryByRole("button", { name: /remove github-ai/i })).toBeNull();

    // Save replaces the whole list.
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith("/observe", { groups: ["github-apps", "github-gaming"] }),
    );
  });

  it("takes a group name by hand when the caller's group list has no further group", async () => {
    observes(OBSERVED);
    user.groups = [...CALLER_GROUPS.slice(0, 2)];
    put.mockResolvedValue({ groups: [...OBSERVED, "github-handmade"], warnings: [] });
    renderSettings();
    await screen.findByText("github-apps");

    // No group left to pick: the control is a free-text field, not a picker.
    expect(screen.queryByRole("combobox")).toBeNull();
    await userEvent.type(screen.getByLabelText(/group to observe/i), "github-handmade");
    await userEvent.click(screen.getByRole("button", { name: "Add" }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() =>
      expect(put).toHaveBeenCalledWith("/observe", { groups: [...OBSERVED, "github-handmade"] }),
    );
  });

  it("leaves Add disabled for a name already in the draft", async () => {
    observes(OBSERVED);
    renderSettings();
    await screen.findByText("github-ai");

    // The picker only offers the groups not observed yet; a name typed by hand
    // that is already in the draft leaves Add disabled, so the draft holds it
    // once and the save sends no duplicate.
    await userEvent.type(screen.getByLabelText(/group to observe/i), "github-ai");
    const add = screen.getByRole("button", { name: "Add" }) as HTMLButtonElement;
    expect(add.disabled).toBe(true);
    // The save is untouched: nothing moved into the draft.
    expect(put).not.toHaveBeenCalled();
  });

  it("shows the 403 message when the caller is not an admin", async () => {
    observes(OBSERVED);
    put.mockRejectedValue(httpError("only an admin may set the observed groups", { status: 403 }));
    renderSettings();
    await screen.findByText("github-ai");

    // A change first, so Save is not the disabled pristine form.
    await userEvent.click(screen.getByRole("button", { name: /remove github-ai/i }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("only an admin may set the observed groups")).toBeDefined();
    // Nothing changed: the stored list still stands.
    expect(screen.getByText("github-ai")).toBeDefined();
  });

  it("shows the warnings the save answered, without error styling", async () => {
    observes(OBSERVED);
    put.mockResolvedValue({
      groups: ["github-apps"],
      warnings: ['no agents in "github-nope" are visible to you — check the name, or that you may read the group'],
    });
    renderSettings();
    await screen.findByText("github-ai");

    await userEvent.click(screen.getByRole("button", { name: /remove github-ai/i }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText(/no agents in "github-nope" are visible/)).toBeDefined();
    // The warnings are a calm notice, not an error: no alert is raised.
    const notice = screen.getByTestId("notice");
    expect(notice.getAttribute("data-variant")).toBe("info");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("shows the warnings the read answered", async () => {
    get.mockResolvedValue({
      groups: ["github-ai"],
      warnings: ['no agents in "github-ai" are visible to you — check the name, or that you may read the group'],
    });
    renderSettings();

    expect(await screen.findByText(/no agents in "github-ai" are visible/)).toBeDefined();
  });

  it("says so when the list cannot be read", async () => {
    get.mockRejectedValue(httpError("store unreadable", { status: 500 }));
    renderSettings();

    expect(await screen.findByText("store unreadable")).toBeDefined();
    expect(screen.getByTestId("notice").getAttribute("data-variant")).toBe("err");
  });

  it("says so when the save is refused for another reason", async () => {
    observes(OBSERVED);
    put.mockRejectedValue(httpError("the group list is malformed", { status: 400 }));
    renderSettings();
    await screen.findByText("github-ai");

    await userEvent.click(screen.getByRole("button", { name: /remove github-ai/i }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText("the group list is malformed")).toBeDefined();
    // The draft stands, so the admin can fix it and save again.
    expect(screen.getByRole("button", { name: "Save" })).toBeDefined();
  });

  it("shows no edit controls to a non-admin", async () => {
    user.isAdmin = false;
    observes(OBSERVED);
    renderSettings();

    expect(await screen.findByText("github-ai")).toBeDefined();
    const panel = screen.getByTestId("panel");
    expect(within(panel).queryByRole("button", { name: "Save" })).toBeNull();
    expect(within(panel).queryByRole("button", { name: "Add" })).toBeNull();
    expect(within(panel).queryByRole("combobox")).toBeNull();
    expect(within(panel).queryAllByRole("button")).toHaveLength(0);
    expect(screen.getByText(/only an admin can change the observed groups/i)).toBeDefined();
    expect(put).not.toHaveBeenCalled();
  });
});
