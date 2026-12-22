import type { PersonaCard } from "@evergenie/sdk-web";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen } from "@testing-library/react";
import type { ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { type Parental, parentalQuery, toParental } from "../../data/parental";
import { menuQuery } from "../../data/queries";
import { PersonaIntro, PersonasSettings } from "./PersonasSettings";
import { personasQuery } from "./queries";
import { SettingsHome } from "./SettingsHome";
import { SettingsLayout, settingsCategories, visibleSettingsCategories } from "./SettingsLayout";

const media = vi.hoisted(() => ({ desktop: true }));

vi.mock("../../lib/media", async (actual) => ({
  ...(await actual<typeof import("../../lib/media")>()),
  useIsDesktop: () => media.desktop,
}));

vi.mock("@tanstack/react-router", () => ({
  Link: ({ to, children, ...rest }: { to: string; children: ReactNode }) => (
    <a href={to} {...rest}>
      {children}
    </a>
  ),
  Navigate: () => null,
  useNavigate: () => () => {},
  useSearch: () => ({}),
}));

function renderWith(node: ReactNode, parental: Parental) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: Number.POSITIVE_INFINITY } },
  });
  client.setQueryData(parentalQuery().queryKey, parental);
  client.setQueryData(menuQuery().queryKey, {
    tucked: [{ id: "core.policy", title: "權限申請", route: "/policy", badge: 0 }],
  });
  return render(<QueryClientProvider client={client}>{node}</QueryClientProvider>);
}

const locked: Parental = { locked: true, manager: "家長" };
const open: Parental = { locked: false, manager: "家長" };
const notice = "這個家由家長管理，秘書的設定要請家長改。";

beforeEach(() => {
  media.desktop = true;
});
afterEach(cleanup);

// 家長鎖（DEV-182）：孩子的家鎖上後，設定只剩通知、顯示、裝置推播，頂端寫這個家由誰管理。
describe("家長鎖上時的設定頁", () => {
  test("TestParentalLockedSettingsOnlyBasicThree：鎖上只剩常用的通知、顯示、裝置推播；沒鎖跟原本一樣", () => {
    const tabs = visibleSettingsCategories(true).flatMap((c) => c.tabs);
    expect(tabs).toEqual(["notify", "display", "devices"]);
    expect(visibleSettingsCategories(false)).toBe(settingsCategories);
  });

  test("沒有 parental 欄位或 locked 是假＝沒鎖；manager 沒填寫「家長」", () => {
    expect(toParental(undefined)).toEqual({ locked: false, manager: "家長" });
    expect(toParental({ locked: true })).toEqual({ locked: true, manager: "家長" });
    expect(toParental({ locked: true, manager: " 媽媽 " })).toEqual({
      locked: true,
      manager: "媽媽",
    });
  });

  test("TestParentalLockedSettingsNavShowsNotice：桌機的分頁清單只有三個、頂端有說明，收起來的頁面不列", () => {
    renderWith(
      <SettingsLayout tab="notify" intro="通知的說明">
        <p>通知的內容</p>
      </SettingsLayout>,
      locked,
    );
    const nav = screen.getByRole("navigation", { name: "設定分頁" });
    const links = Array.from(nav.querySelectorAll("a")).map((a) => a.getAttribute("href"));
    expect(links).toEqual(["/settings/notify", "/settings/display", "/settings/devices"]);
    expect(screen.getByTestId("parental-notice").textContent).toBe(notice);
    expect(screen.getByText("通知的內容")).toBeTruthy();
    expect(screen.queryByTestId("settings-tucked")).toBeNull();
  });

  test("說明裡的管理人照 manager 寫", () => {
    renderWith(
      <SettingsLayout tab="display" intro="">
        <p>內容</p>
      </SettingsLayout>,
      { locked: true, manager: "媽媽" },
    );
    expect(screen.getByTestId("parental-notice").textContent).toBe(
      "這個家由媽媽管理，秘書的設定要請媽媽改。",
    );
  });

  test("直接打網址進被鎖的分頁（職位與秘書）：只畫說明，不畫內容", () => {
    renderWith(
      <SettingsLayout tab="agents" intro="職位的說明">
        <p>秘書的設定</p>
      </SettingsLayout>,
      locked,
    );
    expect(screen.getByTestId("parental-notice").textContent).toBe(notice);
    expect(screen.queryByText("秘書的設定")).toBeNull();
    expect(screen.queryByText("職位的說明")).toBeNull();
  });

  test("沒鎖：分頁清單照舊十三個、沒有說明、收起來的頁面照列", () => {
    renderWith(
      <SettingsLayout tab="agents" intro="職位的說明">
        <p>秘書的設定</p>
      </SettingsLayout>,
      open,
    );
    const nav = screen.getByRole("navigation", { name: "設定分頁" });
    expect(nav.querySelectorAll("a")).toHaveLength(13);
    expect(screen.queryByTestId("parental-notice")).toBeNull();
    expect(screen.getByText("秘書的設定")).toBeTruthy();
    expect(screen.getByTestId("settings-tucked")).toBeTruthy();
  });

  test("手機的設定首頁：鎖上只列三個、頂端有說明", () => {
    media.desktop = false;
    renderWith(<SettingsHome />, locked);
    const home = screen.getByTestId("settings-home");
    const links = Array.from(home.querySelectorAll("a")).map((a) => a.getAttribute("href"));
    expect(links).toEqual(["/settings/notify", "/settings/display", "/settings/devices"]);
    expect(screen.getByTestId("parental-notice").textContent).toBe(notice);
  });
});

const official: PersonaCard = {
  slug: "sample",
  name: "範例",
  source: "official",
  status: "live",
} as PersonaCard;

describe("家長鎖上時的角色頁", () => {
  test("TestParentalLockedPersonaHasNoEditButtons：介紹只看內文，沒有複製、修改、上線、說話測試", () => {
    renderWith(<PersonaIntro card={official} body="她很愛做實驗。" />, locked);
    expect(screen.getByTestId("persona-body-readonly").textContent).toBe("她很愛做實驗。");
    expect(screen.queryAllByRole("button")).toHaveLength(0);
    expect(screen.queryByText("複製成我的")).toBeNull();
  });

  test("沒鎖：官方角色照舊有「複製成我的」", () => {
    renderWith(<PersonaIntro card={official} body="她很愛做實驗。" />, open);
    expect(screen.getByText("複製成我的")).toBeTruthy();
  });

  test("角色清單：鎖上沒有新增、匯入、匯出的選單，也沒有說話層強度；頂端有說明", () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Number.POSITIVE_INFINITY } },
    });
    client.setQueryData(parentalQuery().queryKey, locked);
    client.setQueryData(personasQuery.queryKey, [official]);
    render(
      <QueryClientProvider client={client}>
        <PersonasSettings />
      </QueryClientProvider>,
    );
    expect(screen.getByTestId("parental-notice").textContent).toBe(notice);
    expect(screen.queryByTestId("persona-list-menu")).toBeNull();
    expect(screen.queryByText("說話層強度")).toBeNull();
    expect(screen.getAllByText("範例").length).toBeGreaterThan(0);
  });
});
