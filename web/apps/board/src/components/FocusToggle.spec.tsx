import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";
import type { Site } from "../data/sites";
import { FocusToggle } from "./FocusToggle";

// 詳情頁的「放進今天三件」（DEV-180，WEB-201）：那台現在不能用（siteUsable）就不畫，不送到不能用的台。
const site = (state: Site["state"]): Site => ({
  key: "amy-office",
  base: "https://amy-office.example.ts.net",
  primary: false,
  label: "amy-office",
  machine: "",
  env: "prod",
  version: "",
  boardApi: 1,
  publicUrl: "",
  color: "",
  state,
  reason: "",
});
const found = vi.hoisted(() => ({ site: undefined as unknown }));
vi.mock("../data/sites", async (orig) => ({
  ...(await orig<typeof import("../data/sites")>()),
  useSite: () => found.site,
}));

function show() {
  const client = new QueryClient();
  const ref = site("ok");
  // 那台的總覽已經讀到（不在名單上）。
  client.setQueryData(["site", ref.key, "overview"], { waiting_total: 0, unread: 0, focus: [] });
  return render(
    <QueryClientProvider client={client}>
      <FocusToggle kind="reminder" id="R-1" site={ref} />
    </QueryClientProvider>,
  );
}

afterEach(() => {
  cleanup();
  found.site = undefined;
});

describe("FocusToggle", () => {
  test("TestFocusToggleHiddenWhenSiteUnusable：那台能用才畫，連不上、太舊、找不到都不畫", () => {
    found.site = site("ok");
    show();
    expect(screen.getByTestId("focus-toggle").textContent).toBe("放進今天三件");
    for (const state of ["down", "old"] as const) {
      cleanup();
      found.site = site(state);
      show();
      expect(screen.queryByTestId("focus-toggle")).toBeNull();
    }
    cleanup();
    found.site = undefined;
    show();
    expect(screen.queryByTestId("focus-toggle")).toBeNull();
  });
});
