import { fireEvent, render, screen } from '@testing-library/react'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import CompleteSignupPage from './CompleteSignupPage'
import NewTeamPage from './NewTeamPage'
import SignupPage from './SignupPage'

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

afterEach(() => {
  vi.unstubAllGlobals()
  window.location.hash = ''
})

describe('signup', () => {
  it('sends a link and tells the person to check their email', async () => {
    const fetchMock = vi.fn(async (url: string) =>
      url.endsWith('/auth-config')
        ? json({ hosted: true, email_signup_enabled: true, github_auth_enabled: false })
        : json({ status: 'ok' }),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(<SignupPage />, { wrapper: MemoryRouter })

    fireEvent.change(await screen.findByLabelText('Email address'), {
      target: { value: 'dev@example.com' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Continue with email' }))

    expect(await screen.findByText('Check your email')).toBeInTheDocument()
    expect(screen.queryByText('Continue with GitHub')).not.toBeInTheDocument()
  })

  it('sends the token from the link with the new password', async () => {
    window.location.hash = '#token=abc'
    const fetchMock = vi.fn<typeof fetch>(async () =>
      json({ redirect_to: '/new-team' }),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <MemoryRouter initialEntries={['/signup/complete']}>
        <Routes>
          <Route path="/signup/complete" element={<CompleteSignupPage />} />
          <Route path="/new-team" element={<p>team step</p>} />
        </Routes>
      </MemoryRouter>,
    )

    fireEvent.change(screen.getByLabelText('Password'), {
      target: { value: 'password123' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Create account' }))

    expect(await screen.findByText('team step')).toBeInTheDocument()
    expect(JSON.parse(fetchMock.mock.calls[0][1]?.body as string)).toEqual({
      token: 'abc',
      password: 'password123',
    })
  })

  it('opens the team at the address the server chose', async () => {
    vi.stubGlobal('fetch', vi.fn(async () => json({ slug: 'acme-1f2e3d' })))
    render(
      <MemoryRouter initialEntries={['/new-team']}>
        <Routes>
          <Route path="/new-team" element={<NewTeamPage />} />
          <Route path="/acme-1f2e3d/overview" element={<p>team home</p>} />
        </Routes>
      </MemoryRouter>,
    )

    fireEvent.change(screen.getByLabelText('Team name'), {
      target: { value: 'Acme' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Create team' }))

    expect(await screen.findByText('team home')).toBeInTheDocument()
  })
})
