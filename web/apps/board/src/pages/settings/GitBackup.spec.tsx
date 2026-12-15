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
        pruneMediaHistory: state.prune,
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
    await waitFor(() => expect(state.prune).toHaveBeenCalledWith({}));
  });

  // 這台沒有 git：說原因（不是紅的）。
  test("TestGitBackupShowsProblem", async () => {
    state.status.mockResolvedValue({ ...base, problem: "這台電腦沒有 git，git 備份沒在做" });
    renderGit();
    expect((await screen.findByTestId("git-problem")).textContent).toContain("沒有 git");
  });
});
