import { formatBasisPoints, formatMinor, formatSignedMinor } from "@/lib/domain/money";

// The API stores approval payloads as JSON; int64 and basis-point values arrive as decimal strings.
// Anything that does not match the expected shape falls back to a generic line, never a crash.

const FINANCE_LABELS: Record<string, string> = {
  "finance.budget_change": "Budget change",
  "finance.cost_allocation": "Cost allocation",
};

export function approvalKindLabel(kind: string): string {
  return FINANCE_LABELS[kind] ?? kind;
}

const INT = /^-?\d+$/;

function intField(p: Record<string, unknown>, key: string): bigint | undefined {
  const v = p[key];
  if (typeof v === "string" && INT.test(v)) return BigInt(v);
  if (typeof v === "number" && Number.isSafeInteger(v)) return BigInt(v);
  return undefined;
}

/** Short readable lines for a finance approval, or null for kinds this module does not know. */
export function summarizeFinancePayload(kind: string, payload: Record<string, unknown> | null): string[] | null {
  if (kind !== "finance.budget_change" && kind !== "finance.cost_allocation") return null;
  const unreadable = ["The payload could not be read. Open the approval record for the raw values."];
  if (!payload) return unreadable;

  if (kind === "finance.budget_change") {
    const amount = intField(payload, "amount_minor");
    const previous = intField(payload, "previous_amount_minor");
    const delta = intField(payload, "delta_minor");
    const currency = typeof payload.currency === "string" ? payload.currency : undefined;
    if (amount === undefined) return unreadable;
    const lines = [`Amount: ${formatMinor(amount, currency)}`];
    if (previous !== undefined) lines.push(`Previous: ${formatMinor(previous, currency)}`);
    if (delta !== undefined) lines.push(`Delta: ${formatSignedMinor(delta, currency)}`);
    return lines;
  }

  const lines = Array.isArray(payload.lines) ? payload.lines : null;
  if (!lines) return unreadable;
  return lines.map((raw) => {
    const l = (raw ?? {}) as Record<string, unknown>;
    const bp = intField(l, "basis_points");
    const share = bp !== undefined && bp >= 0n && bp <= 10000n ? formatBasisPoints(Number(bp)) : "?";
    const center = typeof l.cost_center === "string" ? l.cost_center : "?";
    return `${center}: ${share}`;
  });
}
