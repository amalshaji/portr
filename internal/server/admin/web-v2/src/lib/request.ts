const FALLBACK = "Something went wrong. Try again."

/** An answer the server refused with. `message` is written for people. */
export class RequestError extends Error {
  code: string
  status: number

  constructor(message: string, code: string, status: number) {
    super(message)
    this.code = code
    this.status = status
  }
}

/** Calls the server's API and returns its JSON, or throws a RequestError. */
export async function request<T = unknown>(
  path: string,
  {
    method = "GET",
    body,
    team,
  }: { method?: string; body?: unknown; team?: string } = {},
): Promise<T> {
  let response: Response
  try {
    response = await fetch(`/api/v1${path}`, {
      method,
      headers: {
        "Content-Type": "application/json",
        ...(team && { "x-team-slug": team }),
      },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
  } catch {
    throw new RequestError(
      "Could not reach the server. Check your connection.",
      "offline",
      0,
    )
  }
  const data = await response.json().catch(() => ({}))
  if (!response.ok) {
    throw new RequestError(
      data.message || data.error || FALLBACK,
      data.code || "",
      response.status,
    )
  }
  return data as T
}

/** What to show for anything that request() can throw. */
export const errorText = (error: unknown) =>
  error instanceof Error ? error.message : FALLBACK
