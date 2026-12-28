import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { LoaderCircle } from 'lucide-react'
import AuthCard from '@/components/AuthCard'
import FormError from '@/components/FormError'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

export default function NewTeamPage() {
  const navigate = useNavigate()
  const [name, setName] = useState('')
  const [error, setError] = useState('')
  const [submitting, setSubmitting] = useState(false)

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    if (!name.trim()) {
      setError('Team name is required')
      return
    }

    setSubmitting(true)
    try {
      const res = await fetch('/api/v1/team/', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ name: name.trim() }),
      })
      const data = await res.json()
      if (res.ok) {
        navigate(`/${data.slug}/overview`, { replace: true })
        return
      }
      setError(data.error ?? 'Failed to create the team')
    } catch (err) {
      console.error(err)
      setError('Could not reach the server. Please try again.')
    } finally {
      setSubmitting(false)
    }
  }

  const handleLogout = async () => {
    await fetch('/api/v1/auth/logout', { method: 'POST' })
    navigate('/')
  }

  return (
    <AuthCard
      title="Create your team"
      description="Tunnels, reserved subdomains and settings belong to a team. You will be its owner."
      footer={
        <button
          type="button"
          onClick={handleLogout}
          className="underline underline-offset-4 hover:text-foreground"
        >
          Log out
        </button>
      }
    >
      <form className="space-y-4" onSubmit={handleSubmit} noValidate>
        <div className="space-y-2">
          <Label htmlFor="team-name">Team name</Label>
          <Input
            id="team-name"
            autoComplete="organization"
            placeholder="Acme"
            maxLength={64}
            value={name}
            onChange={(e) => setName(e.target.value)}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? 'team-name-error' : undefined}
          />
          <FormError id="team-name-error" message={error} />
        </div>
        <Button type="submit" disabled={submitting} className="w-full">
          {submitting && <LoaderCircle className="size-4 animate-spin" />}
          Create team
        </Button>
      </form>
    </AuthCard>
  )
}
