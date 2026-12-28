import moment from "moment"

/** "3 hours" — a single coarse unit, for prose. */
export const humanizeTimeMs = (ms: number): string => {
  const seconds = Math.floor(ms / 1000)
  const minutes = Math.floor(seconds / 60)
  const hours = Math.floor(minutes / 60)
  const days = Math.floor(hours / 24)
  const months = Math.floor(days / 30)
  const years = Math.floor(months / 12)

  if (years > 0) {
    return `${years} years`
  }
  if (months > 0) {
    return `${months} months`
  }
  if (days > 0) {
    return `${days} days`
  }
  if (hours > 0) {
    return `${hours} hours`
  }
  if (minutes > 0) {
    return `${minutes} minutes`
  }
  if (seconds > 0) {
    return `${seconds} seconds`
  }
  return "0 seconds"
}

/**
 * "2d 18h 51m 40s" — every unit down to seconds, largest non-zero first.
 * Used for connection durations and server uptime, which are read as precise
 * measurements rather than prose.
 */
export const formatDuration = (ms: number): string => {
  const clamped = Math.max(0, ms)
  const seconds = Math.floor(clamped / 1000) % 60
  const minutes = Math.floor(clamped / (1000 * 60)) % 60
  const hours = Math.floor(clamped / (1000 * 60 * 60)) % 24
  const days = Math.floor(clamped / (1000 * 60 * 60 * 24))

  if (days > 0) return `${days}d ${hours}h ${minutes}m ${seconds}s`
  if (hours > 0) return `${hours}h ${minutes}m ${seconds}s`
  if (minutes > 0) return `${minutes}m ${seconds}s`
  return `${seconds}s`
}

/** "48 min", "3 hr 10 min", "2 days 4 hr": how long a tunnel was open. */
export const shortDuration = (ms: number): string => {
  const seconds = Math.max(0, Math.floor(ms / 1000))
  if (seconds < 60) return `${seconds} sec`
  const minutes = Math.floor(seconds / 60)
  if (minutes < 60) return `${minutes} min`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours} hr${minutes % 60 ? ` ${minutes % 60} min` : ""}`
  const days = Math.floor(hours / 24)
  return `${days} ${days === 1 ? "day" : "days"}${hours % 24 ? ` ${hours % 24} hr` : ""}`
}

/** "just now", "12 min ago", "3 hr ago", "2 days ago". */
export const relativeTime = (value: string, now: number = Date.now()) => {
  const minutes = Math.floor((now - new Date(value).getTime()) / 60000)
  if (minutes < 1) return "just now"
  if (minutes < 60) return `${minutes} min ago`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `${hours} hr ago`
  const days = Math.floor(hours / 24)
  return `${days} ${days === 1 ? "day" : "days"} ago`
}

/** "Today, 16:20", "Yesterday, 18:42", "26 Dec, 12:31", "3 Nov 2025, 09:00". */
export const dayAndTime = (value: string, now: number = Date.now()) => {
  const date = moment(value)
  const today = moment(now)
  if (date.isSame(today, "day")) return date.format("[Today], HH:mm")
  if (date.isSame(today.clone().subtract(1, "day"), "day")) {
    return date.format("[Yesterday], HH:mm")
  }
  return date.format(date.isSame(today, "year") ? "D MMM, HH:mm" : "D MMM YYYY, HH:mm")
}
