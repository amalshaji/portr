/**
 * The page to open after signing in, if it is on this server. Anyone can write
 * the address of the sign-in page, so other sites are ignored.
 */
export function readNext(search = window.location.search) {
  const next = new URLSearchParams(search).get("next")
  if (!next?.startsWith("/")) return null
  try {
    const url = new URL(next, window.location.origin)
    if (url.origin !== window.location.origin) return null
    const path = url.pathname + url.search + url.hash
    // "/.//elsewhere" parses to a path that a browser would open as a site.
    return path.startsWith("//") ? null : path
  } catch {
    return null
  }
}

/** Pages behind sign-in can belong to the server, so this loads them afresh. */
export const openPage = (path: string) => window.location.assign(path)
