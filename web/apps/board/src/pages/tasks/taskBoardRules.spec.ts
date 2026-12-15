import { afterEach, describe, expect, test } from "vitest";
import {
  awaitingClose,
  canDrag,
  columnOf,
  dropStatus,
  needsConfirm,
  nextStatus,
  parseLayout,
  readTaskLayout,
  writeTaskLayout,
} from "./taskBoardRules";

// DEV-174（作者 2026-12-15）：桌機任務看板，拖卡片改狀態（WEB-195）。
describe("任務看板的欄與拖拉", () => {
  test("一種未結狀態一欄，等外部跟進行中同一欄，完成與不做了同一欄，不認得的不放", () => {
    expect(columnOf({ status: "idea" })).toBe("idea");
    expect(columnOf({ status: "waiting_external" })).toBe("doing");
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

  test("等外部是進行中欄裡的標籤：拖回同一欄不改，換標籤走「⋯」", () => {
    expect(dropStatus({ status: "waiting_external" }, "doing")).toBeNull();
    expect(dropStatus({ status: "doing" }, "waiting_external")).toBeNull();
    expect(dropStatus({ status: "waiting_external" }, "idea")).toBe("idea");
    expect(nextStatus({ status: "waiting_external" }, "doing")).toBe("doing");
    expect(nextStatus({ status: "doing" }, "waiting_external")).toBe("waiting_external");
    expect(nextStatus({ status: "doing" }, "waiting_user")).toBeNull();
    expect(nextStatus({ status: "done" }, "doing")).toBeNull();
  });

  test("結單才要再確認", () => {
    expect(needsConfirm("done")).toBe(true);
    expect(needsConfirm("cancelled")).toBe(true);
    expect(needsConfirm("idea")).toBe(false);
  });

  test("最後一欄是結束了、還沒按 Close 收走的；收走（封存）就不在", () => {
    expect(awaitingClose({ status: "done", archived: false })).toBe(true);
    expect(awaitingClose({ status: "cancelled", archived: false })).toBe(true);
    expect(awaitingClose({ status: "done", archived: true })).toBe(false);
    expect(awaitingClose({ status: "doing", archived: false })).toBe(false);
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
