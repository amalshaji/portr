import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { addCsrfTokenToFetch } from './csrf'

const sent = vi.fn<(request: Request) => Promise<Response>>()
const originalFetch = window.fetch

beforeEach(() => {
  sent.mockReset().mockResolvedValue(new Response('{}'))
  vi.spyOn(document, 'cookie', 'get').mockReturnValue('a=b; __Host-portr_csrf=token')
  window.fetch = sent as unknown as typeof fetch
  addCsrfTokenToFetch()
})

afterEach(() => {
  window.fetch = originalFetch
  vi.restoreAllMocks()
})

const tokenSentTo = async (path: string, method: string) => {
  await fetch(new URL(path, window.location.origin), { method })
  return sent.mock.calls[0][0].headers.get('X-CSRF-Token')
}

describe('addCsrfTokenToFetch', () => {
  it('adds the token to changes', async () => {
    expect(await tokenSentTo('/api/v1/team/', 'POST')).toBe('token')
  })

  it('leaves reads alone', async () => {
    expect(await tokenSentTo('/api/v1/team/', 'GET')).toBeNull()
  })

  it('never sends the token to another site', async () => {
    expect(await tokenSentTo('https://other.example/api', 'POST')).toBeNull()
  })
})
