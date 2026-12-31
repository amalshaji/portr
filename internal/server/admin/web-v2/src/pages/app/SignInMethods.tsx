import { useEffect, useState } from "react"
import { useParams, useSearchParams } from "react-router-dom"
import { Github, LoaderCircle, LogIn } from "lucide-react"
import { toast } from "sonner"
import Panel from "@/components/Panel"
import { GoogleLogo } from "@/components/SignInButtons"
import { Button } from "@/components/ui/button"
import { useAuthConfig } from "@/lib/auth-config"
import { providerName, type Identities } from "@/lib/identities"
import { openPage } from "@/lib/next"
import { errorText, request } from "@/lib/request"

const providers = [
  { id: "github", icon: <Github aria-hidden="true" /> },
  { id: "google", icon: <GoogleLogo /> },
]

/** Why connecting an account failed, from the address the server returns to. */
const connectError = (code: string) =>
  ({
    other_account_connected:
      "Another account of this kind is already connected. Disconnect it first.",
    account_taken: "That account is already connected to another Portr account.",
    signed_out: "You were signed out meanwhile. Try again.",
    "google-cancelled": "You did not finish at Google, so nothing changed.",
    "no-code": "You did not finish at GitHub, so nothing changed.",
  })[code] ?? "The account could not be connected. Try again."

export default function SignInMethods() {
  const { team } = useParams<{ team: string }>()
  const [params, setParams] = useSearchParams()
  const { config } = useAuthConfig()
  const [identities, setIdentities] = useState<Identities | null>(null)
  const [error, setError] = useState("")
  const [busy, setBusy] = useState("")

  useEffect(() => {
    request<Identities>("/user/me/identities")
      .then(setIdentities)
      .catch((err) => setError(errorText(err)))
  }, [])

  // The provider sends people back here with the result in the address.
  useEffect(() => {
    const connected = params.get("connected")
    const failed = params.get("connect_error")
    if (!connected && !failed) return
    if (connected) toast.success(`${providerName(connected)} connected`)
    if (failed) setError(connectError(failed))
    setParams({}, { replace: true })
  }, [params, setParams])

  if (!config) return null
  const enabled: Record<string, boolean> = {
    github: config.github_auth_enabled,
    google: config.google_auth_enabled,
  }
  const accountOf = (id: string) =>
    identities?.data.find(({ provider }) => provider === id)
  const shown = providers.filter(({ id }) => enabled[id] || accountOf(id))
  if (shown.length === 0) return null

  const run = async (id: string, action: () => Promise<void>) => {
    setBusy(id)
    setError("")
    try {
      await action()
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy("")
    }
  }

  const connect = (id: string) =>
    run(id, async () => {
      const { redirect_to } = await request<{ redirect_to: string }>(
        `/user/me/identities/${id}/connect`,
        { method: "POST", body: { next: `/${team}/my-account` } },
      )
      openPage(redirect_to)
    })

  const disconnect = (id: string) =>
    run(id, async () => {
      await request(`/user/me/identities/${id}`, { method: "DELETE" })
      setIdentities(await request<Identities>("/user/me/identities"))
      toast.success(
        `${providerName(id)} disconnected. Your other sessions are signed out.`,
      )
    })

  return (
    <Panel
      icon={<LogIn />}
      title="Ways to sign in"
      description={
        config.password_enabled
          ? "Connect an account to sign in without your password."
          : "There’s no password to remember. Keep at least one of these connected."
      }
      flush
    >
      <ul className="divide-y">
        {shown.map(({ id, icon }) => {
          const name = providerName(id)
          const account = accountOf(id)
          return (
            <li key={id} className="flex items-center gap-3 px-5 py-3">
              <span className="[&_svg]:size-4">{icon}</span>
              <span className="min-w-0 flex-1 text-sm">
                <span className="block font-medium">{name}</span>
                <span className="block truncate text-muted-foreground">
                  {!identities
                    ? "Checking"
                    : !account
                      ? "Not connected"
                      : ["Connected", account.name || account.email]
                          .filter(Boolean)
                          .join(" as ")}
                </span>
              </span>
              <Button
                variant="outline"
                aria-label={`${account ? "Disconnect" : "Connect"} ${name}`}
                disabled={
                  !identities ||
                  !!busy ||
                  (!!account && !identities.can_disconnect)
                }
                onClick={() => void (account ? disconnect(id) : connect(id))}
              >
                {busy === id && <LoaderCircle className="animate-spin" />}
                {account ? "Disconnect" : "Connect"}
              </Button>
            </li>
          )
        })}
      </ul>
      {error && (
        <p
          role="alert"
          className="border-t px-5 py-3 text-sm text-destructive"
        >
          {error}
        </p>
      )}
    </Panel>
  )
}
