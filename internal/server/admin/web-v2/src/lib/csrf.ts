const SAFE_METHODS = ['GET', 'HEAD', 'OPTIONS']

function readCsrfToken() {
  const prefix = '__Host-portr_csrf='
  return document.cookie
    .split('; ')
    .find((cookie) => cookie.startsWith(prefix))
    ?.slice(prefix.length)
}

/**
 * The server refuses changes without this token. Adding it in one place means
 * a new fetch call cannot forget it. Other sites never receive it.
 */
export function addCsrfTokenToFetch() {
  const originalFetch = window.fetch.bind(window)

  window.fetch = (input, init) => {
    const request = new Request(input, init)
    const token = readCsrfToken()
    if (
      token &&
      !SAFE_METHODS.includes(request.method) &&
      new URL(request.url).origin === window.location.origin
    ) {
      request.headers.set('X-CSRF-Token', token)
    }
    return originalFetch(request)
  }
}
