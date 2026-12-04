// Exact money and percentage arithmetic. Values are BigInt or integer strings; floats never touch money.

/** int64 maximum, the API's amount type. */
const INT64_MAX = 9223372036854775807n;
/** The request body is JSON-stringified, so amounts travel as JSON numbers and must stay within 2^53 - 1. */
const WIRE_MAX = BigInt(Number.MAX_SAFE_INTEGER);

// shortcut: zero- and three-decimal currencies are listed by hand (not exhaustive); any other code is
// treated as two decimals, and the entry form refuses the listed ones. Upgrade when the API checks exponents.
const ZERO_DECIMAL = new Set(["BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF"]);
const THREE_DECIMAL = new Set(["BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND"]);

/** Minor-unit exponent for a currency, using the hand-kept list above (default 2). */
export function currencyExponent(currency: string): number {
  if (ZERO_DECIMAL.has(currency)) return 0;
  if (THREE_DECIMAL.has(currency)) return 3;
  return 2;
}

export class MoneyError extends Error {}

const DECIMAL = /^(\d+)(?:\.(\d+))?$/;

/** Parses "12", "12.3" or "12.34" into the scaled integer for `scale` decimals, exactly. */
function parseScaled(input: string, scale: number): bigint {
  const text = input.trim();
  const m = DECIMAL.exec(text);
  if (!m) throw new MoneyError("Enter a plain decimal number such as 1234.56 (no sign, commas or exponent).");
  const whole = m[1] ?? "0";
  const frac = m[2] ?? "";
  if (frac.length > scale) {
    throw new MoneyError(scale === 0 ? "No decimal places are allowed." : `Use at most ${scale} decimal places.`);
  }
  return BigInt(whole + frac.padEnd(scale, "0"));
}

/**
 * Major-unit text (for example "1234.50") to minor units. Only exponent 2 is accepted here:
 * a currency with another exponent is refused by the caller, see `assertEntryCurrency`.
 */
export function parseMajorToMinor(input: string): bigint {
  const minor = parseScaled(input, 2);
  if (minor < 1n) throw new MoneyError("The amount must be greater than zero.");
  if (minor > INT64_MAX) throw new MoneyError("The amount is too large.");
  return minor;
}

/** Refuses currencies whose minor-unit exponent is not 2, because the entry form only scales by 2. */
export function assertEntryCurrency(currency: string): void {
  const exp = currencyExponent(currency);
  if (exp !== 2) {
    throw new MoneyError(
      `${currency} has ${exp} minor-unit digits. The form enters two-decimal currencies only; ask the owner before adding it.`,
    );
  }
}

/** Minor units to the JSON number sent to the API. Refuses values JSON numbers cannot carry exactly. */
export function toWireMinor(minor: bigint): number {
  if (minor > WIRE_MAX) throw new MoneyError("The amount is too large to send from this form.");
  return Number(minor);
}

/** Groups the digits of a non-negative integer string with commas: "1234567" -> "1,234,567". */
function group(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

/**
 * Minor units (bigint, integer number or integer string) to display text, for example
 * "1,234.50 EUR". Exact for any int64 value; a JSON number above 2^53 has already lost
 * precision in the response parser (see the budget loader).
 */
export function formatMinor(minor: bigint | number | string, currency?: string): string {
  const exp = currency ? currencyExponent(currency) : 2;
  const value = BigInt(minor);
  const negative = value < 0n;
  const abs = negative ? -value : value;
  const digits = abs.toString().padStart(exp + 1, "0");
  const whole = exp === 0 ? digits : digits.slice(0, digits.length - exp);
  const frac = exp === 0 ? "" : `.${digits.slice(digits.length - exp)}`;
  const text = `${negative ? "-" : ""}${group(whole)}${frac}`;
  return currency ? `${text} ${currency}` : text;
}

/** Signed delta for display, for example "+500.00 EUR" or "-12.00 EUR". */
export function formatSignedMinor(minor: bigint | number | string, currency?: string): string {
  const value = BigInt(minor);
  const text = formatMinor(value < 0n ? -value : value, currency);
  return value < 0n ? `-${text}` : `+${text}`;
}

/** Basis points (1/100 of a percent) to "33.33%". Integer arithmetic only. */
export function formatBasisPoints(bp: number): string {
  if (!Number.isInteger(bp) || bp < 0) throw new MoneyError("Basis points must be a non-negative integer.");
  return `${Math.floor(bp / 100)}.${String(bp % 100).padStart(2, "0")}%`;
}

/** Percent text entered in a form ("33.33") to basis points (3333). Refuses more than 2 decimals. */
export function parsePercentToBasisPoints(input: string): number {
  const bp = parseScaled(input, 2);
  if (bp < 1n || bp > 10000n) throw new MoneyError("A line share must be between 0.01% and 100%.");
  return Number(bp);
}
