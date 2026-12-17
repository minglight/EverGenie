import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test } from "vitest";
import { PriorityBadge, priorityTags } from "./PriorityBadge";

afterEach(cleanup);

// 重要緊急的小標（DEV-179）：有字、不只靠顏色；分級與放了幾天照伺服器給的。
describe("priorityTags", () => {
  const texts = (p: Parameters<typeof priorityTags>[0]) => priorityTags(p).map((x) => x.text);
  test("三種分級各一個字", () => {
    expect(texts({ tier: "first" })).toEqual(["先做"]);
    expect(texts({ tier: "important" })).toEqual(["重要"]);
    expect(texts({ tier: "urgent" })).toEqual(["緊急"]);
    expect(texts({})).toEqual([]);
  });
  test("放了幾天：重要的寫在同一個字裡；先做的多一個", () => {
    expect(texts({ tier: "important", staleDays: 5 })).toEqual(["重要，放了 5 天"]);
    expect(texts({ tier: "first", staleDays: 4 })).toEqual(["先做", "放了 4 天"]);
  });
  test("超過了取代緊急；先做也標超過了", () => {
    expect(texts({ tier: "urgent", overdue: true })).toEqual(["超過了"]);
    expect(texts({ tier: "first", overdue: true })).toEqual(["先做", "超過了"]);
    expect(texts({ overdue: true })).toEqual(["超過了"]);
  });
  test("不認得的分級不畫", () => {
    expect(texts({ tier: "someday" })).toEqual([]);
  });
});

describe("PriorityBadge", () => {
  test("畫出字；沒東西就不畫", () => {
    const { container, rerender } = render(<PriorityBadge tier="first" staleDays={0} />);
    expect(screen.getByTestId("priority-badge").textContent).toBe("先做");
    expect(container.querySelector('[data-tier="first"]')?.className).toContain("bg-danger");
    rerender(<PriorityBadge />);
    expect(screen.queryByTestId("priority-badge")).toBeNull();
  });
});
