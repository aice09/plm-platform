import { describe, expect, it } from "vitest";
import {
  assertEntryCurrency,
  currencyExponent,
  formatBasisPoints,
  formatMinor,
  formatSignedMinor,
  MoneyError,
  parseMajorToMinor,
  parsePercentToBasisPoints,
  toWireMinor,
} from "@/lib/domain/money";

describe("parseMajorToMinor", () => {
  it("parses decimal strings to exact integer minor units", () => {
    expect(parseMajorToMinor("1234")).toBe(123400n);
    expect(parseMajorToMinor("1234.5")).toBe(123450n);
    expect(parseMajorToMinor("1234.50")).toBe(123450n);
    expect(parseMajorToMinor("0.01")).toBe(1n);
    expect(parseMajorToMinor("  12.5  ")).toBe(1250n);
  });

  it("avoids floating-point drift (0.1 + 0.2 is exactly 0.30)", () => {
    expect(0.1 + 0.2 === 0.3).toBe(false); // why the code never sums floats
    const sum = parseMajorToMinor("0.10") + parseMajorToMinor("0.20");
    expect(sum).toBe(30n);
    expect(formatMinor(sum, "EUR")).toBe("0.30 EUR");
  });

  it("keeps large values exact beyond 2^53", () => {
    expect(parseMajorToMinor("90071992547409.93")).toBe(9007199254740993n);
    // The int64 maximum in minor units: 9223372036854775807.
    expect(parseMajorToMinor("92233720368547758.07")).toBe(9223372036854775807n);
  });

  it("refuses more than 2 decimal places", () => {
    expect(() => parseMajorToMinor("1.001")).toThrow(MoneyError);
    expect(() => parseMajorToMinor("1.234")).toThrow("Use at most 2 decimal places.");
    expect(() => parseMajorToMinor("92233720368547758.08")).toThrow("too large");
  });

  it("refuses signs, separators, exponents, blanks and zero", () => {
    for (const bad of ["-1", "+1", "1,000.00", "1e3", "", "   ", "abc", "1.2.3", "0", "0.00"]) {
      expect(() => parseMajorToMinor(bad), bad).toThrow(MoneyError);
    }
  });
});

describe("currency exponent shortcut", () => {
  it("treats unlisted codes as 2 decimals and refuses the listed other exponents", () => {
    expect(currencyExponent("EUR")).toBe(2);
    expect(currencyExponent("JPY")).toBe(0);
    expect(currencyExponent("KWD")).toBe(3);
    expect(() => assertEntryCurrency("EUR")).not.toThrow();
    expect(() => assertEntryCurrency("JPY")).toThrow("0 minor-unit digits");
    expect(() => assertEntryCurrency("KWD")).toThrow("3 minor-unit digits");
  });
});

describe("toWireMinor", () => {
  it("accepts values a JSON number carries exactly and refuses larger ones", () => {
    expect(toWireMinor(BigInt(Number.MAX_SAFE_INTEGER))).toBe(Number.MAX_SAFE_INTEGER);
    expect(() => toWireMinor(BigInt(Number.MAX_SAFE_INTEGER) + 1n)).toThrow("too large");
  });
});

describe("formatMinor", () => {
  it("groups thousands and always shows two decimals", () => {
    expect(formatMinor(0n)).toBe("0.00");
    expect(formatMinor(5n)).toBe("0.05");
    expect(formatMinor(123456789n, "EUR")).toBe("1,234,567.89 EUR");
    expect(formatMinor(-1250n, "EUR")).toBe("-12.50 EUR");
  });

  it("is exact for the int64 maximum and for numeric input", () => {
    expect(formatMinor(9223372036854775807n, "EUR")).toBe("92,233,720,368,547,758.07 EUR");
    expect(formatMinor(100000, "USD")).toBe("1,000.00 USD");
  });

  it("uses the currency's own exponent for display", () => {
    expect(formatMinor(1234, "JPY")).toBe("1,234 JPY");
    expect(formatMinor(1234567, "KWD")).toBe("1,234.567 KWD");
  });
});

describe("formatSignedMinor", () => {
  it("shows the sign of a delta", () => {
    expect(formatSignedMinor(500n, "EUR")).toBe("+5.00 EUR");
    expect(formatSignedMinor(-1200n, "EUR")).toBe("-12.00 EUR");
  });
});

describe("basis points", () => {
  it("formats basis points with two decimals", () => {
    expect(formatBasisPoints(3333)).toBe("33.33%");
    expect(formatBasisPoints(10000)).toBe("100.00%");
    expect(formatBasisPoints(5)).toBe("0.05%");
  });

  it("parses a percent entry to basis points and refuses more than 2 decimals or out of range", () => {
    expect(parsePercentToBasisPoints("33.33")).toBe(3333);
    expect(parsePercentToBasisPoints("100")).toBe(10000);
    expect(parsePercentToBasisPoints("0.01")).toBe(1);
    expect(() => parsePercentToBasisPoints("33.333")).toThrow(MoneyError);
    expect(() => parsePercentToBasisPoints("0")).toThrow(MoneyError);
    expect(() => parsePercentToBasisPoints("100.01")).toThrow(MoneyError);
  });
});
