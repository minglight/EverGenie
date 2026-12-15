import { describe, expect, test } from "vitest";
import {
  isPlainClick,
  parsePeekSearch,
  peekSearch,
  peekTarget,
  withoutPeek,
} from "./taskPeekSearch";

// DEV-174（作者 2026-12-15）：任務看板點卡片從右邊滑出詳情面板，網址記開著哪張（WEB-195）。
describe("詳情面板的網址參數", () => {
  test("peek 是單號；別台帶 peekHome；討論分頁帶 peekTab=chat", () => {
    expect(parsePeekSearch({ peek: "SEC-3" })).toEqual({
      peek: "SEC-3",
      peekHome: undefined,
      peekTab: undefined,
    });
    expect(parsePeekSearch({ peek: "OF-9", peekHome: "office", peekTab: "chat" })).toEqual({
      peek: "OF-9",
      peekHome: "office",
      peekTab: "chat",
    });
  });

  test("沒有 peek（或空白、不是字串）就整組不收；不認得的分頁當細節", () => {
    expect(parsePeekSearch({})).toEqual({});
    expect(parsePeekSearch({ peek: "  ", peekHome: "office", peekTab: "chat" })).toEqual({});
    expect(parsePeekSearch({ peek: 12, peekTab: "chat" })).toEqual({});
    expect(parsePeekSearch({ peek: "SEC-3", peekTab: "notes" }).peekTab).toBeUndefined();
  });

  test("主伺服器不帶 peekHome、細節不帶 peekTab；跟解析來回一致", () => {
    expect(peekSearch("", "SEC-3")).toEqual({
      peek: "SEC-3",
      peekHome: undefined,
      peekTab: undefined,
    });
    expect(peekSearch("office", "OF-9", "chat")).toEqual({
      peek: "OF-9",
      peekHome: "office",
      peekTab: "chat",
    });
    expect(parsePeekSearch({ ...peekSearch("office", "OF-9", "chat") })).toEqual(
      peekSearch("office", "OF-9", "chat"),
    );
  });

  test("關面板只拿掉面板的參數，版面與篩選照留", () => {
    expect(withoutPeek({ layout: "board", peek: "SEC-3", peekHome: "office" })).toEqual({
      layout: "board",
      peek: undefined,
      peekHome: undefined,
      peekTab: undefined,
    });
  });
});

describe("找回點開面板的元素", () => {
  test("台的 key 加單號；主伺服器的 key 是空字串，跟別台同編號的分得開", () => {
    expect(peekTarget("", "SEC-3")).toBe("/SEC-3");
    expect(peekTarget("office", "SEC-3")).toBe("office/SEC-3");
  });
});

describe("哪些點擊開面板", () => {
  const click = {
    button: 0,
    metaKey: false,
    ctrlKey: false,
    shiftKey: false,
    altKey: false,
    defaultPrevented: false,
  };
  test("一般左鍵開面板", () => {
    expect(isPlainClick(click)).toBe(true);
  });
  test("⌘／Ctrl／Shift／Alt＋點、中鍵、別人已攔下的，照連結原本的樣子", () => {
    expect(isPlainClick({ ...click, metaKey: true })).toBe(false);
    expect(isPlainClick({ ...click, ctrlKey: true })).toBe(false);
    expect(isPlainClick({ ...click, shiftKey: true })).toBe(false);
    expect(isPlainClick({ ...click, altKey: true })).toBe(false);
    expect(isPlainClick({ ...click, button: 1 })).toBe(false);
    expect(isPlainClick({ ...click, defaultPrevented: true })).toBe(false);
  });
});
