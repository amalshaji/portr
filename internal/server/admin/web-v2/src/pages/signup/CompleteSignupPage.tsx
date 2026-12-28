import { useState } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { LoaderCircle } from 'lucide-react'
import AuthCard from '@/components/AuthCard'
import FormError from '@/components/FormError'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

export default function CompleteSignupPage() {
  const navigate = useNavigate()
  const [token] = useState(
    () => new URLSearchParams(window.location.hash.slice(1)).get('token') ?? '',
  )
  const [password, setPassword] = useState('')
  const [passwordError, setPasswordError] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setPasswordError('')
    setError('')
    if (password.length < 8) {
      setPasswordError('Password must be at least 8 characters')
      return
    }

    setSubmitting(true)
    try {
      const res = await fetch('/api/v1/auth/signup/complete', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ token, password }),
      })
      const data = await res.json()
      if (res.ok) {
        navigate(data.redirect_to, { replace: true })
        return
      }
      setPasswordError(data.password ?? '')
      setError(data.error ?? '')
    } catch (err) {
      console.error(err)
      setError('Could not reach the server. Please try again.')
    } finally {
      setSubmitting(false)
    }
  }

  if (!token) {
    return (
      <AuthCard
        title="This link is incomplete"
        description="Open the link from your email again, or ask for a new one."
      >
        <Button asChild className="w-full">
          <Link to="/signup">Get a new link</Link>
        </Button>
      </AuthCard>
    )
  }

  return (
    <AuthCard
      title="Set your password"
      description="Your email is confirmed. Choose a password to finish."
    >
      <form className="space-y-4" onSubmit={handleSubmit} noValidate>
        <div className="space-y-2">
          <Label htmlFor="password">Password</Label>
          <Input
            id="password"
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            aria-invalid={passwordError ? true : undefined}
            aria-describedby={passwordError ? 'password-error' : 'password-hint'}
          />
          {passwordError ? (
            <FormError id="password-error" message={passwordError} />
          ) : (
            <p id="password-hint" className="text-xs text-muted-foreground">
              At least 8 characters.
            </p>
          )}
        </div>
        <FormError id="signup-error" message={error} />
        <Button type="submit" disabled={submitting} className="w-full">
          {submitting && <LoaderCircle className="size-4 animate-spin" />}
          Create account
        </Button>
      </form>
    </AuthCard>
  )
}
