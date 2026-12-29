export type UsageRange = "24h" | "7d" | "30d"

export interface UsageNumbers {
  requests: number
  status_2xx: number
  status_3xx: number
  status_4xx: number
  status_5xx: number
  /** 5xx answers, and requests that got no answer. */
  failures: number
  /** In and out, with headers. */
  bytes: number
  /** Null without any answers to measure. */
  typical_ms: number | null
}

export interface UsageRow extends UsageNumbers {
  /** When the hour or day starts, in the server's reporting time zone. */
  start?: string
  /** Empty for TCP tunnels. */
  address?: string
  person?: { id: number; email: string }
}

export interface UsageReport {
  from: string
  to: string
  total: UsageNumbers
  /** The same length of time before `from`. */
  before: UsageNumbers
  rows: UsageRow[]
  row_count: number
}

/** "the last 7 days", for use inside a sentence. */
export const rangeText: Record<UsageRange, string> = {
  "24h": "the last 24 hours",
  "7d": "the last 7 days",
  "30d": "the last 30 days",
}

/** "14:00" for an hour, "23 Dec" for a day. */
export function periodLabel(start: string, range: UsageRange) {
  if (range === "24h") {
    return new Date(start).toLocaleTimeString("en-GB", {
      hour: "2-digit",
      minute: "2-digit",
    })
  }
  // The day as the server counted it, whatever time zone the browser is in.
  return new Date(`${start.slice(0, 10)}T00:00:00Z`).toLocaleDateString(
    "en-GB",
    { day: "numeric", month: "short", timeZone: "UTC" },
  )
}

export const failureRate = ({
  failures,
  requests,
}: Pick<UsageNumbers, "failures" | "requests">) =>
  requests ? `${((failures / requests) * 100).toFixed(1)}%` : "0%"

/** From this share of failures on, an address is worth a look. */
export const failsOften = ({ failures, requests }: UsageNumbers) =>
  requests > 0 && failures / requests >= 0.05

/** Change in requests in percent, or null when there were none before. */
export const requestChange = ({ total, before }: UsageReport) =>
  before.requests
    ? Math.round((total.requests / before.requests - 1) * 100)
    : null

export const GB = 1e9

const units = [
  { name: "GB", size: GB },
  { name: "MB", size: 1e6 },
  { name: "KB", size: 1e3 },
] as const

/** The largest unit that this many bytes fill, or KB. */
export const byteUnit = (bytes: number) =>
  units.find((unit) => bytes >= unit.size) ?? units[2]

const digits = (value: number) => +value.toFixed(value < 10 ? 1 : 0)

/** "4.2 GB", "310 MB". */
export function dataText(bytes: number) {
  const unit = byteUnit(bytes)
  return `${digits(bytes / unit.size).toLocaleString()} ${unit.name}`
}

/** Bytes as a number of gigabytes, for sentences that name the unit once. */
export const gigabytes = (bytes: number) =>
  +(bytes / GB).toFixed(bytes < GB ? 2 : 1)

/**
 * How many bytes this billing period will have used at its end if it goes on
 * like this, or null while it is too early to say.
 */
export function expectedUse(
  data: { used: number; period_start: string; period_end: string },
  now = Date.now(),
) {
  const start = Date.parse(data.period_start)
  const passed = now - start
  if (passed < 24 * 60 * 60 * 1000) return null
  return (data.used / passed) * (Date.parse(data.period_end) - start)
}

/** The first round number above the highest value, for a chart's scale. */
export function scaleFor(values: number[], smallest: number) {
  const top = Math.max(smallest, ...values)
  const step = 10 ** Math.floor(Math.log10(top))
  return [1, 2, 4, 6, 8, 10].map((n) => n * step).find((n) => n >= top) ?? top
}
