import type { FocusItem } from "@evergenie/sdk-web";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import type { Site } from "../../data/sites";
import { FocusSection } from "./Focus";
import type { SitedFocus } from "./merged";

// 今天三件的畫法（DEV-180，WEB-201）：空的、做完的留在原位、沒有沒做完的（全部做完或空的）才有「再挑一件」、篩選秘書時不畫。
const site = (key: string): Site => ({
  key,
  base: key ? `https://${key}.example.ts.net` : "",
  primary: key === "",
  label: key || "amy-mini",
  machine: "",
  env: "prod",
  version: "",
  boardApi: 1,
  publicUrl: "",
  color: "",
  state: "ok",
  reason: "",
});
const HERE = site("");
const OFFICE = site("amy-office");
const sites = vi.hoisted(() => ({ list: [] as unknown[] }));
vi.mock("../../data/sites", async (orig) => ({
  ...(await orig<typeof import("../../data/sites")>()),
  useSites: () => sites.list,
}));
const filter = vi.hoisted(() => ({ picked: [] as string[] }));
vi.mock("../../data/agentFilter", () => ({
  useAgentFilter: () => ({ picked: filter.picked, one: "" }),
}));
vi.mock("@tanstack/react-router", () => ({
  Link: ({ children, className }: { children: ReactNode; className?: string }) => (
    <a href="/x" className={className}>
      {children}
    </a>
  ),
}));
const actions = vi.hoisted(() => ({ moreFocus: vi.fn(async () => true), swapFocus: vi.fn() }));
vi.mock("../../data/focusActions", () => actions);
vi.mock("./Sections", () => ({
  SectionHeading: ({ title, action }: { title: string; action?: ReactNode }) => (
    <div>
      <h2>{title}</h2>
      {action}
    </div>
  ),
}));

const now = new Date("2027-01-10T09:00:00+08:00");
const row = (id: string, done = false, status = "todo"): SitedFocus => {
  const item: FocusItem = {
    kind: "reminder",
    id,
    title: id,
    status,
    priority_rank: 1,
    stale_days: 0,
    done,
  };
  return { site: HERE, key: `reminder:${id}`, item };
};

function show(items: SitedFocus[]) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <FocusSection items={items} now={now} />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  sites.list = [HERE];
});
afterEach(() => {
  cleanup();
  filter.picked = [];
  vi.clearAllMocks();
});

describe("FocusSection", () => {
  test("TestFocusEmptyExplains：空的寫一行說明與提示；篩選秘書時整段不畫", () => {
    show([]);
    expect(screen.getByTestId("focus-empty").textContent).toContain("今天沒有標重要的事");
    cleanup();
    filter.picked = ["code"];
    show([]);
    expect(screen.queryByTestId("today-focus")).toBeNull();
  });

  test("TestFocusDoneStaysInPlace：做完的留在原位、沒有換一件；標題旁寫做完幾件", () => {
    show([row("R-1", true), row("R-2"), row("R-3", true, "shelved")]);
    const rows = screen.getAllByTestId("focus-row");
    expect(rows.map((r) => r.getAttribute("data-done"))).toEqual(["true", null, "true"]);
    expect(screen.getAllByTestId("focus-swap")).toHaveLength(1);
    expect(rows[2]?.textContent).toContain("擱置了");
    expect(screen.getByTestId("focus-progress").textContent).toBe("做完 2 / 3");
    expect(screen.queryByTestId("focus-all-done")).toBeNull();
  });

  test("TestFocusAllDoneOffersMore：全部做完才有「再挑一件」，按了問伺服器", () => {
    show([row("R-1", true), row("R-2", true)]);
    const box = screen.getByTestId("focus-all-done");
    expect(box.textContent).toContain("今天三件都做完了");
    fireEvent.click(screen.getByRole("button", { name: "再挑一件" }));
    expect(actions.moreFocus).toHaveBeenCalledWith(expect.anything(), [HERE]);
  });

  test("TestFocusEmptyOffersMore：名單是空的也給「再挑一件」，問看板的每一台；篩選秘書時不給", () => {
    sites.list = [HERE, OFFICE];
    show([]);
    const empty = screen.getByTestId("focus-empty");
    fireEvent.click(screen.getByRole("button", { name: "再挑一件" }));
    expect(empty.contains(screen.getByRole("button", { name: "再挑一件" }))).toBe(true);
    expect(actions.moreFocus).toHaveBeenCalledWith(expect.anything(), [HERE, OFFICE]);
    cleanup();
    filter.picked = ["code"];
    show([]);
    expect(screen.queryByRole("button", { name: "再挑一件" })).toBeNull();
  });

  test("TestFocusMoreAsksListedSitesFirst：先問名單上有的台，再問其他台", () => {
    sites.list = [HERE, OFFICE];
    show([{ ...row("R-1", true), site: OFFICE, key: "amy-office/reminder:R-1" }]);
    fireEvent.click(screen.getByRole("button", { name: "再挑一件" }));
    expect(actions.moreFocus).toHaveBeenCalledWith(expect.anything(), [OFFICE, HERE]);
  });

  test("TestFocusNoMoreWhileUndone：還有沒做完的不給「再挑一件」", () => {
    show([row("R-1", true), row("R-2")]);
    expect(screen.queryByRole("button", { name: "再挑一件" })).toBeNull();
  });

  test("TestFocusNoMoreWhenFiltered：篩選秘書時不畫「再挑一件」", () => {
    filter.picked = ["code"];
    show([row("R-1", true)]);
    expect(screen.queryByTestId("focus-all-done")).toBeNull();
  });
});
