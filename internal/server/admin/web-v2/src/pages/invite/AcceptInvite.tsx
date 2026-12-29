import { useEffect, useState } from "react"
import { LoaderCircle } from "lucide-react"
import SignedOutPage from "@/components/SignedOutPage"
import SignInButtons from "@/components/SignInButtons"
import { Button } from "@/components/ui/button"
import { openPage } from "@/lib/next"
import { errorText, request, RequestError } from "@/lib/request"

interface Invite {
  team_name: string
  email: string
  role: "admin" | "member"
  invited_by: string
  expires_at: string
  signed_in_as: string | null
}

const STORED_TOKEN = "portr-invite"

/**
 * The emailed link keeps its token after the #, which browsers do not send to
 * servers. It moves to this tab's storage, so it survives signing in and stays
 * out of the address.
 */
function takeToken() {
  const token = new URLSearchParams(window.location.hash.slice(1)).get("token")
  if (!token) return sessionStorage.getItem(STORED_TOKEN)
  sessionStorage.setItem(STORED_TOKEN, token)
  window.history.replaceState(null, "", window.location.pathname)
  return token
}

export default function AcceptInvite() {
  const [token] = useState(takeToken)
  const [invite, setInvite] = useState<Invite | null>(null)
  const [gone, setGone] = useState(!token)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  const handleError = (err: unknown) => {
    if (err instanceof RequestError && err.code === "invite_gone") {
      sessionStorage.removeItem(STORED_TOKEN)
      setGone(true)
    } else {
      setError(errorText(err))
    }
  }

  useEffect(() => {
    if (!token) return
    request<Invite>("/invite", { method: "POST", body: { token } })
      .then(setInvite)
      .catch(handleError)
  }, [token])

  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    setError("")
    try {
      await action()
    } catch (err) {
      handleError(err)
      setBusy(false)
    }
  }

  const accept = () =>
    run(async () => {
      const { redirect_to } = await request<{ redirect_to: string }>(
        "/invite/accept",
        { method: "POST", body: { token } },
      )
      sessionStorage.removeItem(STORED_TOKEN)
      openPage(redirect_to)
    })

  const switchAccount = () =>
    run(async () => {
      const response = await fetch("/api/v1/auth/logout", { method: "POST" })
      if (!response.ok) throw new Error("You could not be logged out. Try again.")
      setInvite((was) => was && { ...was, signed_in_as: null })
      setBusy(false)
    })

  if (gone) {
    return (
      <SignedOutPage
        title="This invite no longer works"
        description="It was accepted, cancelled or replaced, or it expired. Ask the person who invited you for a new one."
      >
        <Button
          size="lg"
          variant="outline"
          className="mt-8"
          onClick={() => openPage("/")}
        >
          Go to Portr
        </Button>
      </SignedOutPage>
    )
  }

  const problem = error && (
    <p role="alert" className="mt-4 text-sm text-destructive">
      {error}
    </p>
  )
  if (!invite) {
    return (
      <SignedOutPage title="Opening your invite">
        {problem}
        {error && (
          <Button
            size="lg"
            variant="outline"
            className="mt-6"
            onClick={() => window.location.reload()}
          >
            Try again
          </Button>
        )}
      </SignedOutPage>
    )
  }

  const rightAccount =
    invite.signed_in_as?.toLowerCase() === invite.email.toLowerCase()
  const until = new Intl.DateTimeFormat("en-GB", {
    day: "numeric",
    month: "long",
  }).format(new Date(invite.expires_at))

  return (
    <SignedOutPage
      title={`Join ${invite.team_name}`}
      description={`${invite.invited_by || "Someone in the team"} invited you as ${invite.role === "admin" ? "an admin" : "a member"}.`}
    >
      <p className="mt-6 border-y py-4 text-sm text-muted-foreground">
        You’ll be able to start tunnels, reserve subdomains and see what the
        team is running.
        {invite.role === "admin" &&
          " You can also invite people and change the team’s settings."}
      </p>
      {!invite.signed_in_as ? (
        <>
          <div className="mt-8">
            <SignInButtons next="/invite" />
          </div>
          <p className="mt-6 text-sm text-muted-foreground [overflow-wrap:anywhere]">
            This invite is for {invite.email} and works until {until}. Your GitHub or
            Google account needs to use that email.
          </p>
        </>
      ) : rightAccount ? (
        <>
          <Button
            size="lg"
            className="mt-8 w-full"
            disabled={busy}
            onClick={() => void accept()}
          >
            {busy && <LoaderCircle className="animate-spin" />}
            Join team
          </Button>
          {problem}
          <p className="mt-6 text-sm text-muted-foreground [overflow-wrap:anywhere]">
            You’re signed in as {invite.email}.
          </p>
        </>
      ) : (
        <>
          <p className="mt-6 text-sm [overflow-wrap:anywhere]">
            This invite is for {invite.email}, but you’re signed in as{" "}
            {invite.signed_in_as}. Log out, then use a GitHub or Google account
            with the invited email.
          </p>
          <Button
            size="lg"
            className="mt-6 w-full"
            disabled={busy}
            onClick={() => void switchAccount()}
          >
            {busy && <LoaderCircle className="animate-spin" />}
            Log out and use another account
          </Button>
          {problem}
        </>
      )}
    </SignedOutPage>
  )
}
