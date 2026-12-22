import { render, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { summaryDay, YesterdayCard } from "./YesterdayCard";

test("凌晨清掉的摘要寫前一天的日期，每行一點", () => {
  const at = new Date(2026, 11, 23, 3, 41).toISOString();
  render(<YesterdayCard summary={{ text: "- 改好對話每晚清掉\n- 等你看摘要", at }} />);
  const card = screen.getByTestId("yesterday-card");
  expect(card.textContent).toContain("12/22 的摘要");
  expect(card.textContent).toContain("・改好對話每晚清掉\n・等你看摘要");
  expect(summaryDay(at)).toBe("12/22");
});

test("沒寫摘要就不出現", () => {
  const { container } = render(<YesterdayCard summary={{ text: "" }} />);
  expect(container.innerHTML).toBe("");
});
