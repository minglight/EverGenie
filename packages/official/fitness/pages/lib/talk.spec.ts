import { describe, expect, test } from "vitest";
import {
  cleanTalk,
  NO_HELPER,
  setSummary,
  TALK_MAX,
  type Talk,
  talkFields,
  talkMessage,
  talkState,
  talksOf,
  toTalk,
} from "./talk";

const talk = (id: string, fields: Record<string, unknown>): Talk => toTalk({ id, fields });

describe("記一組時跟秘書說的話（FIT-21）", () => {
  // 摘要是秘書看的、也是畫面上泡泡上面那行小字：器材、重量 × 次數、感覺；徒手寫單位。
  test("TestTalkSetSummary", () => {
    expect(setSummary({ equipment: "坐姿划船", weight: 40, reps: 10, feel: "吃力" })).toBe(
      "坐姿划船 40 kg × 10（吃力）",
    );
    expect(setSummary({ equipment: "棒式", weight: 0, reps: 30, feel: "剛好" }, "秒")).toBe(
      "棒式 徒手 30 秒（剛好）",
    );
    expect(setSummary({ equipment: "伏地挺身", weight: 0, reps: 12, feel: "" })).toBe(
      "伏地挺身 徒手 12",
    );
  });

  // 傳話帶編號、這組、這次做了幾組、他的原話，並教她把回覆寫回那筆紀錄、不在聊天重講；紅旗症狀照樣叫他停。
  test("TestTalkMessageTellsHowToReply", () => {
    const msg = talkMessage({
      id: "T-7",
      summary: "坐姿划船 40 kg × 10（吃力）",
      total: 5,
      text: "左肩有點卡",
      agent: "health",
    });
    expect(msg).toContain("fitness.talk/T-7");
    expect(msg).toContain("「坐姿划船 40 kg × 10（吃力）」");
    expect(msg).toContain("已經做了 5 組");
    expect(msg).toContain("「左肩有點卡」");
    expect(msg).toContain("一兩句像聊天一樣回我");
    expect(msg).toContain("紅旗症狀就照你職責裡的界線");
    expect(msg).toContain(
      `evergenie data set fitness.talk T-7 --json '{"reply":"…","reply_by":"health","replied_at":"YYYY-MM-DD HH:MM"}'`,
    );
    expect(msg).toContain("聊天裡不用再說一次");
  });

  // 狀態：回了就顯示回覆；傳話失敗顯示原因；不到 10 分鐘「…」；超過 10 分鐘說她還在忙。
  test("TestTalkStateThinkingLateRepliedFailed", () => {
    const now = new Date(2026, 11, 18, 19, 30);
    const base = { date: "2026-12-18", text: "這組太輕", workout: "W-1" };
    expect(talkState(talk("T-1", { ...base, at: "2026-12-18 19:25" }), now)).toBe("thinking");
    expect(talkState(talk("T-1", { ...base, at: "2026-12-18 19:20" }), now)).toBe("late");
    expect(
      talkState(talk("T-1", { ...base, at: "2026-12-18 19:29", reply: "下組加 2.5" }), now),
    ).toBe("replied");
    // 很久以前說的、後來才回：照樣顯示回覆。
    expect(talkState(talk("T-1", { ...base, at: "2026-12-18 10:00", reply: "好" }), now)).toBe(
      "replied",
    );
    expect(
      talkState(talk("T-1", { ...base, at: "2026-12-18 19:29", send_error: NO_HELPER }), now),
    ).toBe("failed");
    // 回覆只有空白不算回了；時間看不懂就不讓「…」一直轉。
    expect(talkState(talk("T-1", { ...base, at: "2026-12-18 19:29", reply: "  " }), now)).toBe(
      "thinking",
    );
    expect(talkState(talk("T-1", { ...base, at: "" }), now)).toBe("late");
  });

  test("TestTalksOfActiveWorkoutOldToNew", () => {
    const list = [
      talk("T-10", { workout: "W-2", at: "2026-12-18 19:05", text: "b" }),
      talk("T-9", { workout: "W-2", at: "2026-12-18 19:05", text: "a" }),
      talk("T-3", { workout: "W-1", at: "2026-12-17 19:00", text: "舊的" }),
      talk("T-11", { workout: "W-2", at: "2026-12-18 19:01", text: "最早" }),
    ];
    expect(talksOf(list, "W-2").map((t) => t.text)).toEqual(["最早", "a", "b"]);
    // 收操後沒有進行中的訓練：不列。
    expect(talksOf(list, undefined)).toEqual([]);
  });

  test("TestTalkFieldsAndClean", () => {
    expect(cleanTalk("   ")).toBe("");
    expect(cleanTalk("  左肩卡  ")).toBe("左肩卡");
    expect(Array.from(cleanTalk("累".repeat(TALK_MAX + 20)))).toHaveLength(TALK_MAX);
    const input = {
      at: "2026-12-18 19:05",
      workout: "W-2",
      set: 3,
      equipment: "腿推",
      summary: "腿推 80 kg × 10（剛好）",
      text: "膝蓋有點緊",
      agent: "health",
    };
    expect(talkFields(input)).toEqual({
      date: "2026-12-18",
      at: "2026-12-18 19:05",
      workout: "W-2",
      set: 3,
      equipment: "腿推",
      summary: "腿推 80 kg × 10（剛好）",
      text: "膝蓋有點緊",
      agent: "health",
    });
    // 家裡沒有健康秘書：一開始就帶原因（不傳話）。
    expect(talkFields({ ...input, sendError: NO_HELPER })).toMatchObject({ send_error: NO_HELPER });
  });
});
