import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Github, LoaderCircle, Eye, EyeOff, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import SignedOutPage from '@/components/SignedOutPage'
import SignInButtons, { providerButton } from '@/components/SignInButtons'
import { useAuthConfig } from '@/lib/auth-config'
import { openPage, readNext } from '@/lib/next'
import { rupees } from '@/pages/billing/api'
import NotFound from '@/pages/NotFound'
import { getResponseMessage } from './auth-errors'

/** The sign-in page. Hosted servers word it differently for new people. */
export default function HomePage({ signUp = false }: { signUp?: boolean }) {
  const { config, failed } = useAuthConfig()
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const [emailError, setEmailError] = useState('')
  const [passwordError, setPasswordError] = useState('')
  const [loginLoading, setLoginLoading] = useState(false)
  const [showPassword, setShowPassword] = useState(false)
  const [rememberMe, setRememberMe] = useState(false)
  const [message, setMessage] = useState(() => {
    const code = new URLSearchParams(window.location.search).get('code')
    return code ? getResponseMessage(code) : ''
  })

  const next = readNext()
  const isSuperUserSignup = config?.is_first_signup ?? false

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
        // On a new server there is no page to go back to yet.
        openPage((!isSuperUserSignup && next) || redirect_to)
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

  if (!config) {
    return failed ? (
      <SignedOutPage
        title="Portr is not answering"
        description="Check that the server is running, then try again."
      >
        <Button
          size="lg"
          variant="outline"
          className="mt-8"
          onClick={() => window.location.reload()}
        >
          Try again
        </Button>
      </SignedOutPage>
    ) : null
  }
  if (signUp && !config.hosted) return <NotFound />

  const errorBox = message && (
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
  )

  if (config.hosted) {
    const search = next ? `?next=${encodeURIComponent(next)}` : ''
    return (
      <SignedOutPage
        title={signUp ? 'Create your account' : 'Log in to Portr'}
        description={
          !signUp
            ? 'Use the account you signed up with.'
            : config.lowest_price > 0
              ? `You’ll choose a plan next, from ${rupees(config.lowest_price)} a month.`
              : 'It only takes a GitHub or Google account.'
        }
      >
        <div className="mt-8">
          {errorBox}
          <SignInButtons
            github={config.github_auth_enabled}
            google={config.google_auth_enabled}
            next={next}
          />
        </div>
        <p className="mt-8 text-sm text-muted-foreground">
          {signUp ? 'Already have an account?' : 'New to Portr?'}{' '}
          <Link
            to={{ pathname: signUp ? '/' : '/signup', search }}
            className="text-foreground underline underline-offset-4"
          >
            {signUp ? 'Log in' : 'Create an account'}
          </Link>
        </p>
      </SignedOutPage>
    )
  }

  return (
    <SignedOutPage
      title={isSuperUserSignup ? 'Create the admin account' : 'Log in to Portr'}
      description={
        isSuperUserSignup
          ? 'This server has no admin yet. The account you create here becomes the superuser.'
          : 'Use your account on this server.'
      }
    >
      <div className="mt-8">
        {errorBox}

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

            <SignInButtons
              github={config.github_auth_enabled}
              google={config.google_auth_enabled}
              next={next}
            />
            {!config.github_auth_enabled && !config.google_auth_enabled && (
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
      </div>
    </SignedOutPage>
  )
}
