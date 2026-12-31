import { useEffect, useState } from "react"
import CodeForm, { ResendCode } from "@/components/CodeForm"
import SignedOutPage from "@/components/SignedOutPage"
import { Button } from "@/components/ui/button"
import { useAuthConfig } from "@/lib/auth-config"
import { openPage } from "@/lib/next"
import { errorText, request, RequestError } from "@/lib/request"
import NotFound from "@/pages/NotFound"
import CreateTeamForm from "./CreateTeamForm"
import OpenTeams from "./OpenTeams"

export interface OpenTeam {
  id: number
  name: string
}

interface OpenTeamsAnswer {
  data: OpenTeam[]
  email: string
  email_confirmed: boolean
}

/** Where new people land: join a team that takes their address, or make one. */
export default function NewTeam() {
  const { config } = useAuthConfig()
  const [open, setOpen] = useState<OpenTeamsAnswer | null>(null)
  const [loaded, setLoaded] = useState(false)
  // A team that lets them in once a code shows that the address is theirs.
  const [confirming, setConfirming] = useState<OpenTeam | null>(null)
  const hosted = config?.hosted ?? false

  useEffect(() => {
    if (!hosted) return
    request<OpenTeamsAnswer>("/user/me/open-teams")
      .then(setOpen)
      // They can still create a team.
      .catch((err) => console.error("Failed to load open teams:", err))
      .finally(() => setLoaded(true))
  }, [hosted])

  if (!config) return null
  if (!hosted) return <NotFound />
  if (!loaded) return null

  const sendCode = () =>
    request<void>("/user/me/email/confirm", { method: "POST" })

  const join = async (team: OpenTeam) => {
    try {
      const { redirect_to } = await request<{ redirect_to: string }>(
        `/user/me/open-teams/${team.id}/join`,
        { method: "POST" },
      )
      openPage(redirect_to)
    } catch (err) {
      if (!(err instanceof RequestError) || err.code !== "email_not_confirmed") {
        throw err
      }
      await sendCode()
      setConfirming(team)
    }
  }

  if (confirming && open) {
    return (
      <SignedOutPage
        title={`Join ${confirming.name}`}
        description={
          <>
            To show that you still use it, enter the 6-digit code we sent to{" "}
            <span className="text-foreground">{open.email}</span>.
          </>
        }
      >
        <div className="mt-8">
          <CodeForm
            action="Join team"
            onSubmit={async (code) => {
              await request("/user/me/email/verify", {
                method: "POST",
                body: { code },
              })
              await join(confirming)
            }}
          />
        </div>
        <div className="mt-6 flex flex-wrap items-center gap-x-6 text-sm">
          <ResendCode onResend={sendCode} />
          <Button
            variant="link"
            size="lg"
            className="px-0"
            onClick={() => setConfirming(null)}
          >
            Create a team instead
          </Button>
        </div>
      </SignedOutPage>
    )
  }

  const form = (
    <CreateTeamForm
      onCreated={(slug) =>
        // Without a plan the team cannot open tunnels yet.
        openPage(`/${slug}/${config.billing_enabled ? "choose-plan" : "overview"}`)
      }
    />
  )
  const about =
    "You’ll be its owner. Working alone? You still get a team, with just you in it."

  if (!open?.data.length) {
    return (
      <SignedOutPage title="Create a team" description={about}>
        {form}
        {open && <SignedInAs email={open.email} />}
      </SignedOutPage>
    )
  }
  return (
    <SignedOutPage
      title="Join your team"
      description="Your email address lets you in without an invite."
    >
      <OpenTeams teams={open.data} onJoin={join} />
      <h2 className="mt-12 text-lg font-semibold tracking-tight">
        Or create a new team
      </h2>
      <p className="mt-1 text-muted-foreground">{about}</p>
      {form}
      <SignedInAs email={open.email} />
    </SignedOutPage>
  )
}

/** The way out for someone who signed in with the wrong account. */
function SignedInAs({ email }: { email: string }) {
  const [error, setError] = useState("")

  const logOut = async () => {
    try {
      await fetch("/api/v1/auth/logout", { method: "POST" })
      openPage("/")
    } catch (err) {
      setError(errorText(err))
    }
  }

  return (
    <p className="mt-8 text-sm text-muted-foreground [overflow-wrap:anywhere]">
      Signed in as {email}.{" "}
      <button
        type="button"
        className="text-foreground underline underline-offset-4"
        onClick={() => void logOut()}
      >
        Log out
      </button>
      {error && (
        <span role="alert" className="mt-2 block text-destructive">
          {error}
        </span>
      )}
    </p>
  )
}
