import { afterEach, describe, expect, test } from "vitest";
import {
  canDrag,
  columnOf,
  dropStatus,
  isRecentClosed,
  needsConfirm,
  parseLayout,
  readTaskLayout,
  writeTaskLayout,
} from "./taskBoardRules";

// DEV-174（作者 2026-12-15）：桌機任務看板，拖卡片改狀態（WEB-195）。
describe("任務看板的欄與拖拉", () => {
  test("一種未結狀態一欄，完成與不做了同一欄，不認得的不放", () => {
    expect(columnOf({ status: "idea" })).toBe("idea");
    expect(columnOf({ status: "waiting_user" })).toBe("waiting_user");
    expect(columnOf({ status: "done" })).toBe("closed");
    expect(columnOf({ status: "cancelled" })).toBe("closed");
    expect(columnOf({ status: "someday" as never })).toBeNull();
  });

  test("拖進去會改成那個狀態；等你不能拖進去、原地不送、結束的拖不動", () => {
    expect(dropStatus({ status: "idea" }, "doing")).toBe("doing");
    expect(dropStatus({ status: "waiting_user" }, "doing")).toBe("doing");
    expect(dropStatus({ status: "doing" }, "done")).toBe("done");
    expect(dropStatus({ status: "doing" }, "cancelled")).toBe("cancelled");
    expect(dropStatus({ status: "doing" }, "waiting_user")).toBeNull();
    expect(dropStatus({ status: "doing" }, "doing")).toBeNull();
    expect(dropStatus({ status: "done" }, "doing")).toBeNull();
    expect(canDrag({ status: "cancelled" })).toBe(false);
    expect(canDrag({ status: "waiting_external" })).toBe(true);
  });

  test("結單才要再確認", () => {
    expect(needsConfirm("done")).toBe(true);
    expect(needsConfirm("cancelled")).toBe(true);
    expect(needsConfirm("idea")).toBe(false);
  });

  test("最後一欄只放最近 14 天結束的；沒有結單時間看最後更新", () => {
    const now = new Date("2026-12-15T12:00:00Z");
    expect(isRecentClosed({ closed_at: "2026-12-10T00:00:00Z" }, now)).toBe(true);
    expect(isRecentClosed({ closed_at: "2026-11-20T00:00:00Z" }, now)).toBe(false);
    expect(
      isRecentClosed(
        { closed_at: "0001-01-01T00:00:00Z", updated_at: "2026-12-14T00:00:00Z" },
        now,
      ),
    ).toBe(true);
    expect(isRecentClosed({}, now)).toBe(false);
  });
});

describe("清單／看板記住上次選的", () => {
  afterEach(() => window.localStorage.clear());
  test("沒選過是看板（作者 2026-12-15），選了清單下次還是清單；網址只認 list、board", () => {
    expect(readTaskLayout()).toBe("board");
    writeTaskLayout("list");
    expect(readTaskLayout()).toBe("list");
    writeTaskLayout("board");
    expect(readTaskLayout()).toBe("board");
    expect(parseLayout("board")).toBe("board");
    expect(parseLayout("kanban")).toBeUndefined();
  });
});
