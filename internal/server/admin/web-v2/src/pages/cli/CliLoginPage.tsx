import { useEffect, useState } from "react"
import { Link, useLocation } from "react-router-dom"
import { ArrowRight, Check, Terminal } from "lucide-react"
import SignedOutPage from "@/components/SignedOutPage"
import SignInButtons from "@/components/SignInButtons"
import { Button } from "@/components/ui/button"
import { Label } from "@/components/ui/label"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { useAuthConfig } from "@/lib/auth-config"
import { openPage } from "@/lib/next"
import { errorText, request, RequestError } from "@/lib/request"
import type { AuthConfig, CurrentTeamUser, Team } from "@/types"
import {
  readLoginRequest,
  rememberedTeam,
  rememberTeam,
  type LoginRequest,
} from "./request"

const runAgain = (
  <>
    Run <code>portr auth login</code> again
  </>
)

function TerminalPreview({ team }: { team?: string }) {
  const lines = [
    "$ portr auth login",
    "Opening your browser to sign in…",
    ...(team
      ? [`Signed in to ${team}`, "Next: portr http 3000"]
      : ["Waiting for you to approve"]),
  ]
  return (
    <figure className="mt-10 overflow-hidden rounded-xl border">
      <figcaption className="flex items-center gap-2 border-b px-4 py-2.5 text-sm text-muted-foreground">
        <Terminal className="size-4" aria-hidden="true" />
        Meanwhile, in the terminal
      </figcaption>
      <pre className="overflow-x-auto bg-subtle p-4 font-mono text-[13px] leading-6">
        {lines.join("\n")}
      </pre>
    </figure>
  )
}

/** The page that `portr auth login` opens, before and after approving. */
export default function CliLoginPage() {
  const { search } = useLocation()
  const result = new URLSearchParams(search).get("result")
  if (result) return <Result result={result} />

  const login = readLoginRequest(search)
  if (!login) {
    return (
      <SignedOutPage
        title="This link is not complete"
        description={<>{runAgain} and open the whole link that it shows.</>}
      />
    )
  }
  return <Login login={login} search={search} />
}

function Result({ result }: { result: string }) {
  if (result === "cancelled") {
    return (
      <SignedOutPage
        title="Nothing was connected"
        description={
          <>You can close this tab. {runAgain} whenever you’re ready.</>
        }
      />
    )
  }
  if (result !== "connected") {
    return (
      <SignedOutPage
        title="This machine was not connected"
        description={<>Your terminal says what went wrong. {runAgain} to retry.</>}
      />
    )
  }
  const team = rememberedTeam()
  return (
    <SignedOutPage
      title={
        <>
          <span className="mb-6 flex size-11 items-center justify-center rounded-full border">
            <Check className="size-5" aria-hidden="true" />
          </span>
          You’re connected
        </>
      }
      description="Go back to your terminal. You can close this tab."
    >
      <TerminalPreview team={team?.name ?? "your team"} />
      <Button variant="outline" size="lg" className="mt-6" asChild>
        <a href={team ? `/${team.slug}/overview` : "/"}>
          Open the dashboard <ArrowRight />
        </a>
      </Button>
      <p className="mt-6 text-sm text-muted-foreground">
        To disconnect this machine, rotate your key under Settings, Your
        account.
      </p>
    </SignedOutPage>
  )
}

type Teams = "loading" | "signed-out" | "failed" | Team[]

const signedOut = (error: unknown) =>
  error instanceof RequestError && error.status === 401

function Login({ login, search }: { login: LoginRequest; search: string }) {
  const { config, failed } = useAuthConfig()
  const [teams, setTeams] = useState<Teams>("loading")

  useEffect(() => {
    let current = true
    request<Team[] | null>("/user/me/teams")
      .then((loaded) => current && setTeams(loaded ?? []))
      .catch(
        (err) => current && setTeams(signedOut(err) ? "signed-out" : "failed"),
      )
    return () => {
      current = false
    }
  }, [])

  if (failed || teams === "failed") {
    return (
      <SignedOutPage
        title="Portr is not answering"
        description="Try again. Your terminal waits for a few minutes."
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
    )
  }
  if (!config || teams === "loading") return null
  if (teams === "signed-out") {
    return <SignedOut config={config} next={`/cli/login${search}`} />
  }
  if (teams.length === 0) return <NoTeam hosted={config.hosted} />
  return (
    <Approve
      login={login}
      teams={teams}
      onSignedOut={() => setTeams("signed-out")}
    />
  )
}

function SignedOut({ config, next }: { config: AuthConfig; next: string }) {
  const search = `?next=${encodeURIComponent(next)}`
  return (
    <SignedOutPage
      title="Log in to connect your terminal"
      description="You’ll go straight back to the command line afterwards."
    >
      <div className="mt-8 space-y-2.5">
        <SignInButtons
          github={config.github_auth_enabled}
          google={config.google_auth_enabled}
          next={next}
        />
        {config.password_enabled && (
          <Button size="lg" variant="outline" className="w-full" asChild>
            <Link to={{ pathname: "/", search }}>Log in with a password</Link>
          </Button>
        )}
      </div>
      {config.hosted && (
        <p className="mt-8 text-sm text-muted-foreground">
          New to Portr?{" "}
          <Link
            to={{ pathname: "/signup", search }}
            className="text-foreground underline underline-offset-4"
          >
            Create an account
          </Link>
        </p>
      )}
    </SignedOutPage>
  )
}

function NoTeam({ hosted }: Pick<AuthConfig, "hosted">) {
  return hosted ? (
    <SignedOutPage
      title="Create a team first"
      description={<>A machine connects to a team. {runAgain} once you have one.</>}
    >
      <Button size="lg" className="mt-8" asChild>
        <a href="/new-team">Create a team</a>
      </Button>
    </SignedOutPage>
  ) : (
    <SignedOutPage
      title="You’re not in a team yet"
      description={
        <>Ask an admin of this server to add you to one. {runAgain} after that.</>
      }
    />
  )
}

function Approve({
  login,
  teams,
  onSignedOut,
}: {
  login: LoginRequest
  teams: Team[]
  onSignedOut: () => void
}) {
  const [slug, setSlug] = useState(teams[0].slug)
  const [email, setEmail] = useState("")
  const [error, setError] = useState("")
  const [sending, setSending] = useState(false)

  useEffect(() => {
    let current = true
    request<CurrentTeamUser>("/user/me", { team: teams[0].slug })
      .then(({ user }) => current && setEmail(user.email))
      // The page works without it.
      .catch((err) => console.error("Failed to load the account:", err))
    return () => {
      current = false
    }
  }, [teams])

  const answer = async (cancel: boolean) => {
    setSending(true)
    setError("")
    try {
      const { port, state, challenge } = login
      const { redirect_to } = await request<{ redirect_to: string }>(
        "/cli/authorize",
        {
          method: "POST",
          body: { port, state, challenge, team: slug, cancel },
        },
      )
      const team = teams.find((each) => each.slug === slug)
      if (team && !cancel) rememberTeam(team)
      // The command line answers there and sends the browser back here.
      openPage(redirect_to)
    } catch (err) {
      if (signedOut(err)) return onSignedOut()
      setError(errorText(err))
      setSending(false)
    }
  }

  return (
    <SignedOutPage
      title="Connect this machine?"
      description="The Portr command line wants to open tunnels as you."
    >
      <dl className="mt-8 divide-y rounded-xl border text-[15px]">
        <div className="flex justify-between gap-4 px-4 py-3">
          <dt className="text-muted-foreground">Machine</dt>
          <dd className="min-w-0 text-right [overflow-wrap:anywhere]">
            {login.computer}
          </dd>
        </div>
        {email && (
          <div className="flex justify-between gap-4 px-4 py-3">
            <dt className="text-muted-foreground">Account</dt>
            <dd className="min-w-0 text-right [overflow-wrap:anywhere]">
              {email}
            </dd>
          </div>
        )}
      </dl>

      <div className="mt-6 space-y-2">
        <Label htmlFor="cli-team">Team</Label>
        <Select value={slug} onValueChange={setSlug}>
          <SelectTrigger id="cli-team" className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {teams.map((team) => (
              <SelectItem key={team.slug} value={team.slug}>
                {team.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      {error && (
        <p role="alert" className="mt-4 text-sm text-destructive">
          {error}
        </p>
      )}
      <Button
        size="lg"
        className="mt-6 w-full"
        disabled={sending}
        onClick={() => void answer(false)}
      >
        Connect
      </Button>
      <Button
        size="lg"
        variant="outline"
        className="mt-3 w-full"
        disabled={sending}
        onClick={() => void answer(true)}
      >
        Cancel
      </Button>
      <p className="mt-6 text-sm text-muted-foreground">
        Didn’t run portr auth login yourself? Choose Cancel.
      </p>
      <TerminalPreview />
    </SignedOutPage>
  )
}
