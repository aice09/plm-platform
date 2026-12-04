import { describe, expect, it } from "vitest";
import { allocationTotalBp, isAllocationComplete, MAX_ALLOCATION_LINES } from "@/lib/domain/cost-allocation";

const lines = (...bp: number[]) => bp.map((basisPoints) => ({ basisPoints }));

describe("allocation total in basis points", () => {
  it("is complete only when the lines total exactly 10000 (100.00%)", () => {
    expect(allocationTotalBp(lines(3333, 3333, 3334))).toBe(10000);
    expect(isAllocationComplete(lines(3333, 3333, 3334))).toBe(true);
    expect(isAllocationComplete(lines(3333, 3333, 3333))).toBe(false); // 99.99%
    expect(isAllocationComplete(lines(5000, 5001))).toBe(false); // 100.01%
    expect(isAllocationComplete(lines(10000))).toBe(true);
  });

  it("refuses an empty plan and more than the line cap", () => {
    expect(isAllocationComplete([])).toBe(false);
    const fifty = Array.from({ length: MAX_ALLOCATION_LINES }, () => 200);
    expect(isAllocationComplete(lines(...fifty))).toBe(true);
    const fiftyOne = [...Array.from({ length: MAX_ALLOCATION_LINES }, () => 196), 200]; // 51 lines, 10000 bp
    expect(isAllocationComplete(lines(...fiftyOne))).toBe(false);
    expect(allocationTotalBp(lines(...fiftyOne))).toBe(10000);
  });
});
