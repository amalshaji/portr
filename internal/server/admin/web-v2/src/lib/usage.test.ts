import { describe, expect, it } from "vitest"
import {
  dataText,
  expectedUse,
  failureRate,
  gigabytes,
  periodLabel,
  scaleFor,
} from "./usage"

describe("usage", () => {
  it("names a day as the server counted it", () => {
    expect(periodLabel("2026-12-23T00:00:00+05:30", "7d")).toBe("23 Dec")
  })

  it("writes amounts of data in the unit that fits", () => {
    expect(dataText(0)).toBe("0 KB")
    expect(dataText(449_400_000)).toBe("449 MB")
    expect(dataText(4_240_000_000)).toBe("4.2 GB")
    expect(gigabytes(460_000_000)).toBe(0.46)
  })

  it("works out failures, also without requests", () => {
    expect(failureRate({ failures: 0, requests: 0 })).toBe("0%")
    expect(failureRate({ failures: 3, requests: 200 })).toBe("1.5%")
  })

  it("expects the rest of the month to go on like the start", () => {
    const data = {
      used: 10e9,
      period_start: "2026-12-01T00:00:00Z",
      period_end: "2026-12-31T00:00:00Z",
    }
    expect(expectedUse(data, Date.parse("2026-12-11T00:00:00Z"))).toBe(30e9)
    expect(expectedUse(data, Date.parse("2026-12-01T06:00:00Z"))).toBeNull()
  })

  it("ends a scale on a round number", () => {
    expect(scaleFor([1992, 468], 1)).toBe(2000)
    expect(scaleFor([2039], 1)).toBe(4000)
    expect(scaleFor([], 1)).toBe(1)
  })
})
