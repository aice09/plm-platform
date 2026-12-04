// Cost allocation rules the form enforces before it calls the API. The API checks them again.

export const ALLOCATION_TOTAL_BP = 10000;
export const MAX_ALLOCATION_LINES = 50;

/** Sum of line shares in basis points. Integers only, so the total is exact. */
export function allocationTotalBp(lines: readonly { basisPoints: number }[]): number {
  return lines.reduce((sum, l) => sum + l.basisPoints, 0);
}

/** True only when the lines total exactly 100.00%. */
export function isAllocationComplete(lines: readonly { basisPoints: number }[]): boolean {
  return lines.length >= 1 && lines.length <= MAX_ALLOCATION_LINES && allocationTotalBp(lines) === ALLOCATION_TOTAL_BP;
}
