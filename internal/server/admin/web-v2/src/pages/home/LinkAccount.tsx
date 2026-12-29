import { useCallback, useEffect, useRef, useState, type FormEvent } from "react"
import { Link } from "react-router-dom"
import { LoaderCircle } from "lucide-react"
import CodeForm, { ResendCode } from "@/components/CodeForm"
import SignedOutPage from "@/components/SignedOutPage"
import SignInButtons from "@/components/SignInButtons"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { providerName } from "@/lib/identities"
import { openPage, readNext } from "@/lib/next"
import { errorText, request, RequestError } from "@/lib/request"
import ReviewAccounts from "./ReviewAccounts"

/** What this browser is waiting for after signing in with a new account. */
interface Waiting {
  email: string
  sent: boolean
  has_account: boolean
  connect: { provider: string; name: string } | null
}

export default function LinkAccount() {
  const review = new URLSearchParams(window.location.search).get("review")
  return review ? <ReviewAccounts /> : <ConnectAccount />
}

/**
 * GitHub or Google came back with an account that is not connected yet. A code
 * sent to the email address shows whose Portr account it belongs to.
 */
function ConnectAccount() {
  const next = readNext()
  const [waiting, setWaiting] = useState<Waiting | null>(null)
  const [expired, setExpired] = useState(false)
  const [error, setError] = useState("")
  const started = useRef(false)

  const handleError = useCallback((err: unknown) => {
    if (err instanceof RequestError && err.code === "code_expired") {
      setExpired(true)
    } else {
      setError(errorText(err))
    }
  }, [])

  const send = useCallback(async (email?: string) => {
    const sent = await request<{ email: string }>("/auth/code", {
      method: "POST",
      body: email ? { email } : {},
    })
    setWaiting((was) => was && { ...was, email: sent.email, sent: true })
  }, [])

  const start = useCallback(async () => {
    setError("")
    try {
      const found = await request<Waiting>("/auth/code")
      setWaiting(found)
      // The address is known, so nobody has to ask for the first code.
      if (found.email && !found.sent) await send()
    } catch (err) {
      handleError(err)
    }
  }, [send, handleError])

  useEffect(() => {
    // Asking twice would send two emails, and only the last code works.
    if (started.current) return
    started.current = true
    void start()
  }, [start])

  if (expired) {
    return (
      <SignedOutPage
        title="Sign in again"
        description="This page works for 10 minutes after you sign in, in the same browser."
      >
        <div className="mt-8">
          <SignInButtons next={next} />
        </div>
      </SignedOutPage>
    )
  }
  if (error) {
    return (
      <SignedOutPage title="The code was not sent" description={error}>
        <div className="mt-8 flex flex-wrap items-center gap-x-6 gap-y-3">
          <Button size="lg" variant="outline" onClick={() => void start()}>
            Try again
          </Button>
          <OtherWay next={next} />
        </div>
      </SignedOutPage>
    )
  }
  if (!waiting) return <SignedOutPage title="Checking your account" />

  const provider = providerName(waiting.connect?.provider)

  if (!waiting.email) {
    return (
      <SignedOutPage
        title="Confirm your email address"
        description={`Portr could not get a verified address from ${provider}. We’ll send a code to yours.`}
      >
        <EmailForm onSend={send} />
        <div className="mt-6 text-sm">
          <OtherWay next={next} />
        </div>
      </SignedOutPage>
    )
  }

  const verify = async (code: string) => {
    try {
      const { redirect_to } = await request<{ redirect_to: string }>(
        "/auth/code/verify",
        { method: "POST", body: { code, next: next ?? "" } },
      )
      openPage(redirect_to)
    } catch (err) {
      if (err instanceof RequestError && err.code === "code_expired") {
        setExpired(true)
        return
      }
      throw err
    }
  }

  const address = <span className="text-foreground">{waiting.email}</span>

  return (
    <SignedOutPage
      title={
        waiting.has_account
          ? "You already have a Portr account"
          : "Check your email"
      }
      description={
        !waiting.sent ? (
          <>Sending a 6-digit code to {address}.</>
        ) : waiting.has_account ? (
          <>
            To connect {provider} to it, enter the 6-digit code we sent to{" "}
            {address}.
          </>
        ) : (
          <>Enter the 6-digit code we sent to {address}.</>
        )
      }
    >
      <div className="mt-8">
        <CodeForm
          action={waiting.has_account ? `Connect ${provider}` : "Continue"}
          onSubmit={verify}
        />
      </div>
      <div className="mt-6 flex flex-wrap items-center gap-x-6 text-sm">
        <ResendCode onResend={() => send()} />
        <OtherWay next={next} />
      </div>
    </SignedOutPage>
  )
}

function OtherWay({ next }: { next: string | null }) {
  return (
    <Button variant="link" size="lg" className="px-0" asChild>
      <Link
        to={{
          pathname: "/",
          search: next ? `?next=${encodeURIComponent(next)}` : "",
        }}
      >
        Log in another way
      </Link>
    </Button>
  )
}

function EmailForm({ onSend }: { onSend: (email: string) => Promise<void> }) {
  const [email, setEmail] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!email.trim()) {
      setError("Enter your email address.")
      return
    }
    setBusy(true)
    setError("")
    try {
      await onSend(email.trim())
    } catch (err) {
      setError(errorText(err))
      setBusy(false)
    }
  }

  return (
    <form noValidate className="mt-8 space-y-3" onSubmit={submit}>
      <Label htmlFor="email">Email address</Label>
      <Input
        id="email"
        type="email"
        autoComplete="email"
        placeholder="name@company.com"
        value={email}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? "email-error" : undefined}
        onChange={(event) => {
          setEmail(event.target.value)
          setError("")
        }}
      />
      {error && (
        <p id="email-error" role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <Button type="submit" size="lg" className="w-full" disabled={busy}>
        {busy && <LoaderCircle className="animate-spin" />}
        Send code
      </Button>
    </form>
  )
}
