import { describe, expect, it } from "vitest"
import { dayAndTime, relativeTime, shortDuration } from "./humanize"

const MINUTE = 60_000
const now = new Date(2026, 11, 28, 18, 0).getTime()
const at = (...date: [number, number, number, number, number]) =>
  new Date(...date).toISOString()

describe("humanize", () => {
  it("says how long a tunnel was open", () => {
    expect(shortDuration(40_000)).toBe("40 sec")
    expect(shortDuration(48 * MINUTE)).toBe("48 min")
    expect(shortDuration(190 * MINUTE)).toBe("3 hr 10 min")
    expect(shortDuration(120 * MINUTE)).toBe("2 hr")
    expect(shortDuration(28 * 60 * MINUTE)).toBe("1 day 4 hr")
  })

  it("says how long ago something started", () => {
    const ago = (minutes: number) =>
      relativeTime(new Date(now - minutes * MINUTE).toISOString(), now)
    expect([0, 12, 130, 24 * 60].map(ago)).toEqual([
      "just now",
      "12 min ago",
      "2 hr ago",
      "1 day ago",
    ])
  })

  it("names the day of a closed connection", () => {
    expect(dayAndTime(at(2026, 11, 28, 16, 20), now)).toBe("Today, 16:20")
    expect(dayAndTime(at(2026, 11, 27, 18, 42), now)).toBe("Yesterday, 18:42")
    expect(dayAndTime(at(2026, 11, 26, 12, 31), now)).toBe("26 Dec, 12:31")
    expect(dayAndTime(at(2025, 10, 3, 9, 0), now)).toBe("3 Nov 2025, 09:00")
  })
})
