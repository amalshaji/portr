import { useState, useEffect } from 'react'
import { useNavigate } from 'react-router-dom'
import { Github, LoaderCircle, Eye, EyeOff, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import PortrMark from '@/components/PortrMark'
import type { AuthConfig } from '@/types'
import { getResponseMessage } from './auth-errors'

// White in either theme, with a stronger outline than other buttons.
const providerButton =
  'w-full border border-[#c9c9c9] bg-white text-black hover:bg-[#f2f2f2]'

export default function HomePage() {
  const [isSuperUserSignup, setIsSuperUserSignup] = useState(false)
  const [githubAuthEnabled, setGithubAuthEnabled] = useState(false)
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [emailError, setEmailError] = useState('')
  const [passwordError, setPasswordError] = useState('')
  const [loginLoading, setLoginLoading] = useState(false)
  const [showPassword, setShowPassword] = useState(false)
  const [rememberMe, setRememberMe] = useState(false)
  const [message, setMessage] = useState('')

  const navigate = useNavigate()

  useEffect(() => {
    const urlParams = new URLSearchParams(window.location.search)
    const code = urlParams.get('code')
    if (code) {
      setMessage(getResponseMessage(code))
    }

    const getAuthConfig = async () => {
      try {
        const resp = await fetch('/api/v1/auth/auth-config')
        const data: AuthConfig = await resp.json()
        setIsSuperUserSignup(data.is_first_signup)
        setGithubAuthEnabled(data.github_auth_enabled)
      } catch (err) {
        console.error('Failed to get auth config:', err)
      }
    }

    getAuthConfig()
  }, [])

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault()
    setEmailError('')
    setPasswordError('')

    if (email === '') {
      setEmailError('Email is required')
    }
    if (password === '') {
      setPasswordError('Password is required')
    }
    if (!email || !password) return

    setLoginLoading(true)

    try {
      const res = await fetch('/api/v1/auth/login', {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
        },
        body: JSON.stringify({
          email,
          password,
          remember_me: rememberMe,
        }),
      })

      if (res.ok) {
        const { redirect_to } = await res.json()
        navigate(redirect_to)
      } else {
        const data = await res.json()
        setEmailError(data.email ?? '')
        setPasswordError(data.password ?? '')
      }
    } catch (err) {
      console.error(err)
      setPasswordError('Could not reach the server. Check that it is running.')
    } finally {
      setLoginLoading(false)
    }
  }

  const nextParam = new URLSearchParams(window.location.search).get('next')
  const githubHref = `/api/v1/auth/github${
    nextParam ? `?next=${encodeURIComponent(nextParam)}` : ''
  }`

  return (
    <div className="flex min-h-dvh flex-col">
      <header className="mx-auto flex h-16 w-full max-w-[1120px] items-center px-4 sm:px-6">
        <a
          href="https://portr.dev"
          target="_blank"
          rel="noopener noreferrer"
          className="flex h-9 items-center gap-2 rounded-md text-[17px] font-semibold tracking-tight"
        >
          <PortrMark />
          Portr
        </a>
      </header>

      <main className="mx-auto w-full max-w-[400px] flex-1 px-4 pt-[6vh] pb-20">
        <h1 className="text-[32px] leading-tight font-semibold tracking-[-0.03em]">
          {isSuperUserSignup ? 'Create the admin account' : 'Log in to Portr'}
        </h1>
        <p className="mt-2 mb-8 text-muted-foreground">
          {isSuperUserSignup
            ? 'This server has no admin yet. The account you create here becomes the superuser.'
            : 'Use your account on this server.'}
        </p>

        {message && (
          <div
            id="error-message-box"
            role="alert"
            className="mb-6 flex items-start gap-3 rounded-md border border-destructive/30 bg-destructive/10 p-3"
          >
            <p className="flex-1 text-sm text-foreground">{message}</p>
            <button
              type="button"
              aria-label="Dismiss"
              className="text-muted-foreground transition-colors hover:text-foreground"
              onClick={() => setMessage('')}
            >
              <X className="size-4" />
            </button>
          </div>
        )}

        <form className="space-y-5" onSubmit={handleLogin} noValidate>
          <div className="space-y-2">
            <Label htmlFor="email">Email address</Label>
            <Input
              id="email"
              type="email"
              name="email"
              autoComplete="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="name@company.com"
              aria-invalid={emailError ? true : undefined}
              aria-describedby={emailError ? 'email-error' : undefined}
              required
            />
            {emailError && (
              <p id="email-error" role="alert" className="text-sm text-destructive">
                {emailError}
              </p>
            )}
          </div>

          <div className="space-y-2">
            <Label htmlFor="password">Password</Label>
            <div className="relative">
              <Input
                id="password"
                name="password"
                type={showPassword ? 'text' : 'password'}
                autoComplete={
                  isSuperUserSignup ? 'new-password' : 'current-password'
                }
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="pr-10"
                aria-invalid={passwordError ? true : undefined}
                aria-describedby={passwordError ? 'password-error' : undefined}
                required
              />
              <button
                type="button"
                aria-label={showPassword ? 'Hide password' : 'Show password'}
                aria-pressed={showPassword}
                className="absolute top-1/2 right-3 -translate-y-1/2 text-muted-foreground transition-colors hover:text-foreground"
                onClick={() => setShowPassword(!showPassword)}
              >
                {showPassword ? (
                  <EyeOff className="size-4" />
                ) : (
                  <Eye className="size-4" />
                )}
              </button>
            </div>
            {passwordError && (
              <p
                id="password-error"
                role="alert"
                className="text-sm text-destructive"
              >
                {passwordError}
              </p>
            )}
          </div>

          {!isSuperUserSignup && (
            <div className="flex items-center gap-2">
              <Checkbox
                id="remember-me"
                checked={rememberMe}
                onCheckedChange={(checked) => setRememberMe(checked === true)}
              />
              <Label htmlFor="remember-me" className="font-normal">
                Keep me signed in
              </Label>
            </div>
          )}

          <Button type="submit" size="lg" disabled={loginLoading} className="w-full">
            {loginLoading && <LoaderCircle className="size-4 animate-spin" />}
            {loginLoading
              ? isSuperUserSignup
                ? 'Creating account'
                : 'Logging in'
              : isSuperUserSignup
                ? 'Create account'
                : 'Log in'}
          </Button>
        </form>

        {!isSuperUserSignup && (
          <>
            <div className="my-6 flex items-center gap-3">
              <span className="h-px flex-1 bg-border" />
              <span className="text-sm text-muted-foreground">or</span>
              <span className="h-px flex-1 bg-border" />
            </div>

            {githubAuthEnabled ? (
              <Button size="lg" asChild className={providerButton}>
                <a href={githubHref}>
                  <Github className="size-4" />
                  Continue with GitHub
                </a>
              </Button>
            ) : (
              <>
                <Button
                  size="lg"
                  disabled
                  className={providerButton}
                  aria-describedby="github-disabled-hint"
                >
                  <Github className="size-4" />
                  Continue with GitHub
                </Button>
                <p
                  id="github-disabled-hint"
                  className="mt-2 text-sm text-muted-foreground"
                >
                  GitHub sign-in is turned off for this server.
                </p>
              </>
            )}

            {/* There is no self-serve reset: the only reset endpoint is
                POST /team/users/:id/reset-password, behind RequireAdmin. */}
            <p className="mt-8 text-sm text-muted-foreground">
              Lost your password? A team admin can reset it for you.
            </p>
          </>
        )}
      </main>
    </div>
  )
}
