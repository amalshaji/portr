import { useState } from 'react'
import { Link } from 'react-router-dom'
import { Github, LoaderCircle } from 'lucide-react'
import AuthCard from '@/components/AuthCard'
import FormError from '@/components/FormError'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { useAuthConfig } from '@/hooks/use-auth-config'

const signInFooter = (
  <>
    Already have an account?{' '}
    <Link to="/" className="font-medium text-foreground underline underline-offset-4">
      Sign in
    </Link>
  </>
)

export default function SignupPage() {
  const config = useAuthConfig()
  const [email, setEmail] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [sentTo, setSentTo] = useState('')

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    if (!email.trim()) {
      setError('Email is required')
      return
    }

    setSubmitting(true)
    try {
      const res = await fetch('/api/v1/auth/signup', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ email: email.trim() }),
      })
      if (res.ok) {
        setSentTo(email.trim())
      } else {
        const data = await res.json()
        setError(data.error ?? 'Something went wrong. Please try again.')
      }
    } catch (err) {
      console.error(err)
      setError('Could not reach the server. Please try again.')
    } finally {
      setSubmitting(false)
    }
  }

  if (sentTo) {
    return (
      <AuthCard
        title="Check your email"
        description={
          <>
            We sent a link to{' '}
            <span className="font-medium text-foreground">{sentTo}</span>. Open
            it to finish creating your account. It works for 1 hour.
          </>
        }
        footer="No email after a minute? Check your spam folder, then try again."
      >
        <Button variant="outline" className="w-full" onClick={() => setSentTo('')}>
          Use a different email or resend
        </Button>
      </AuthCard>
    )
  }

  return (
    <AuthCard
      title="Create your account"
      description="Next, you will name your team."
      footer={signInFooter}
    >
      {config && (
        <div className="space-y-6">
          {config.github_auth_enabled && (
            <Button variant="outline" asChild className="w-full">
              <a href="/api/v1/auth/github">
                <Github className="size-4" />
                Continue with GitHub
              </a>
            </Button>
          )}

          {config.github_auth_enabled && config.email_signup_enabled && (
            <div className="flex items-center gap-3">
              <span className="h-px flex-1 bg-border" />
              <span className="text-xs text-muted-foreground">or</span>
              <span className="h-px flex-1 bg-border" />
            </div>
          )}

          {config.email_signup_enabled && (
            <form className="space-y-4" onSubmit={handleSubmit} noValidate>
              <div className="space-y-2">
                <Label htmlFor="email">Email address</Label>
                <Input
                  id="email"
                  type="email"
                  autoComplete="email"
                  placeholder="name@company.com"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  aria-invalid={error ? true : undefined}
                  aria-describedby={error ? 'email-error' : undefined}
                />
                <FormError id="email-error" message={error} />
              </div>
              <Button type="submit" disabled={submitting} className="w-full">
                {submitting && <LoaderCircle className="size-4 animate-spin" />}
                Continue with email
              </Button>
            </form>
          )}
        </div>
      )}
    </AuthCard>
  )
}
