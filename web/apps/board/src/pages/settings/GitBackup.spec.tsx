import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { GitBackup } from "./GitBackup";

const state = vi.hoisted(() => ({ status: vi.fn(), setRemote: vi.fn(), prune: vi.fn() }));

vi.mock("@evergenie/sdk-web", () => {
  class ApiError extends Error {
    readonly code: string;
    constructor(code: string, message: string) {
      super(message);
      this.code = code;
    }
  }
  return {
    ApiError,
    api: {
      backup: {
        gitStatus: state.status,
        setGitRemote: state.setRemote,
        pruneGitHistory: state.prune,
      },
    },
  };
});

vi.mock("@evergenie/ui", async (orig) => ({
  ...(await orig<typeof import("@evergenie/ui")>()),
  showToast: vi.fn(),
}));

const zero = "0001-01-01T00:00:00Z";
const base = {
  text: {
    kind: "text",
    last_at: "2026-12-15T09:00:00+08:00",
    checked_at: "2026-12-15T10:00:00+08:00",
    bytes: 2048,
    files: 12,
    failing_since: zero,
  },
  media: {
    kind: "media",
    last_at: "2026-12-15T09:20:00+08:00",
    checked_at: "2026-12-15T10:20:00+08:00",
    bytes: 3 * 1024 * 1024 * 1024,
    files: 300,
    failing_since: zero,
  },
  push_at: zero,
  push_ok: false,
  reclaimable: 0,
  prune_at: zero,
};

function renderGit() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={client}>
      <GitBackup />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  // 桌機版（設遠端的對話框是置中的那種）
  vi.stubGlobal("matchMedia", (query: string) => ({
    matches: true,
    media: query,
    addEventListener: () => {},
    removeEventListener: () => {},
  }));
  state.status.mockReset();
  state.setRemote.mockReset();
  state.prune.mockReset();
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("git 備份", () => {
  // 兩個 repo 各自的大小與檔數；沒設遠端就說只放在這台；沒有舊紀錄不出「清掉舊紀錄」。
  test("TestGitBackupShowsReposAndNoRemote", async () => {
    state.status.mockResolvedValue(base);
    renderGit();
    expect((await screen.findByTestId("git-repo-text")).textContent).toContain("12 個檔");
    expect(screen.getByTestId("git-repo-media").textContent).toContain("300 個檔");
    expect(screen.getByTestId("git-push").textContent).toContain("只放在這台電腦");
    expect(screen.queryByTestId("git-prune")).toBeNull();
  });

  // 設遠端：送出網址；伺服器擋下帶帳密的網址時，對話框裡寫白話原因。
  test("TestGitBackupSetRemote", async () => {
    const { ApiError } = await import("@evergenie/sdk-web");
    state.status.mockResolvedValue(base);
    state.setRemote.mockRejectedValueOnce(
      new ApiError("invalid", "網址裡不能放帳號或密碼（例如 https://帳號:密碼@…）"),
    );
    state.setRemote.mockResolvedValueOnce({ remote: "git@github.com:me/b.git" });
    renderGit();
    fireEvent.click(await screen.findByTestId("git-remote-edit"));
    fireEvent.change(screen.getByTestId("git-remote-input"), {
      target: { value: "https://me:tok@github.com/me/b.git" },
    });
    fireEvent.click(screen.getByTestId("git-remote-save"));
    await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("帳號或密碼"));
    fireEvent.change(screen.getByTestId("git-remote-input"), {
      target: { value: " git@github.com:me/b.git " },
    });
    fireEvent.click(screen.getByTestId("git-remote-save"));
    await waitFor(() =>
      expect(state.setRemote).toHaveBeenLastCalledWith({ remote: "git@github.com:me/b.git" }),
    );
    await waitFor(() => expect(screen.queryByTestId("git-remote-input")).toBeNull());
  });

  // 推不上去：顯示遠端與白話原因。
  test("TestGitBackupShowsPushFailure", async () => {
    state.status.mockResolvedValue({
      ...base,
      remote: "git@github.com:me/b.git",
      push_at: "2026-12-15T09:00:00+08:00",
      push_ok: false,
      push_error: "這台電腦沒有權限推到那個 repo",
    });
    renderGit();
    expect((await screen.findByTestId("git-remote")).textContent).toBe("git@github.com:me/b.git");
    expect(screen.getByTestId("git-push").textContent).toContain("沒有權限");
  });

  // 清舊紀錄：要先確認（說清楚找不回來），確認了才送；取消什麼都不做。
  test("TestGitBackupPruneNeedsConfirm", async () => {
    state.status.mockResolvedValue({ ...base, reclaimable: 2 * 1024 * 1024 * 1024 });
    state.prune.mockResolvedValue({ started: true });
    renderGit();
    expect((await screen.findByTestId("git-reclaim")).textContent).toContain("2.0 GB");
    fireEvent.click(screen.getByTestId("git-prune"));
    expect(await screen.findByText(/找不回來/)).toBeTruthy();
    fireEvent.click(screen.getByText("取消"));
    expect(state.prune).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("git-prune"));
    fireEvent.click(await screen.findByText("確定清掉"));
    await waitFor(() => expect(state.prune).toHaveBeenCalledWith({ kind: "media" }));
  });

  // 文字的也能清舊紀錄：確認框說清楚以前的版本會不見、遠端也會換掉；確認了才送 kind=text。
  test("TestGitBackupPruneTextNeedsConfirm", async () => {
    state.status.mockResolvedValue(base);
    state.prune.mockResolvedValue({ started: true });
    renderGit();
    fireEvent.click(await screen.findByTestId("git-prune-text"));
    expect(
      await screen.findByText("以前的版本會不見；如果有推到遠端，遠端也會換成只剩現在這版。"),
    ).toBeTruthy();
    fireEvent.click(screen.getByText("取消"));
    expect(state.prune).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("git-prune-text"));
    fireEvent.click(await screen.findByText("確定清掉"));
    await waitFor(() => expect(state.prune).toHaveBeenCalledWith({ kind: "text" }));
  });

  // 沒放進去的檔：看起來像密鑰、太大、讀不到，各一行（數量＋前幾個路徑，多的用…）。
  test("TestGitBackupShowsSkippedFiles", async () => {
    state.status.mockResolvedValue({
      ...base,
      text: {
        ...base.text,
        secret_like: 7,
        secret_like_examples: ["vault/.env", "settings/a.pem"],
        too_big: 1,
        too_big_examples: ["vault/big.bin"],
        unreadable: 1,
        unreadable_examples: ["vault/locked"],
      },
    });
    renderGit();
    expect((await screen.findByTestId("git-skip-secret-text")).textContent).toBe(
      "有 7 個檔看起來像密鑰，沒放進備份：vault/.env、settings/a.pem…",
    );
    expect(screen.getByTestId("git-skip-big-text").textContent).toContain(
      "有 1 個檔太大沒放進文字備份",
    );
    expect(screen.getByTestId("git-skip-unreadable-text").textContent).toContain("vault/locked");
    expect(screen.queryByTestId("git-skip-secret-media")).toBeNull();
  });

  // 遠端被別的方式改過：說先不推，一鍵「確認用這個網址」＝用同一個網址再設一次。
  test("TestGitBackupConfirmChangedRemote", async () => {
    state.status.mockResolvedValue({
      ...base,
      remote: "git@github.com:someone/else.git",
      remote_unconfirmed: true,
    });
    state.setRemote.mockResolvedValue({ remote: "git@github.com:someone/else.git" });
    renderGit();
    expect((await screen.findByTestId("git-push")).textContent).toContain("還沒經過主人確認");
    fireEvent.click(screen.getByTestId("git-remote-confirm"));
    await waitFor(() =>
      expect(state.setRemote).toHaveBeenCalledWith({ remote: "git@github.com:someone/else.git" }),
    );
    expect(screen.getByTestId("git-remote-edit")).toBeTruthy();
  });

  // 這台沒有 git：說原因（不是紅的）。
  test("TestGitBackupShowsProblem", async () => {
    state.status.mockResolvedValue({ ...base, problem: "這台電腦沒有 git，git 備份沒在做" });
    renderGit();
    expect((await screen.findByTestId("git-problem")).textContent).toContain("沒有 git");
  });
});
