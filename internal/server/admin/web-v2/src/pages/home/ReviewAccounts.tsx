import { useEffect, useState } from "react"
import { Github, LoaderCircle } from "lucide-react"
import SignedOutPage from "@/components/SignedOutPage"
import { GoogleLogo } from "@/components/SignInButtons"
import { Button } from "@/components/ui/button"
import {
  providerName,
  type Identities,
  type Identity,
} from "@/lib/identities"
import { openPage, readNext } from "@/lib/next"
import { errorText, request } from "@/lib/request"
import type { Team } from "@/types"

/**
 * Shown once after connecting another way to sign in. Whoever made the account
 * may not be the person who has the email address today.
 */
export default function ReviewAccounts() {
  const [accounts, setAccounts] = useState<Identities | null>(null)
  const [removed, setRemoved] = useState(false)
  const [keysReplaced, setKeysReplaced] = useState(false)
  const [busy, setBusy] = useState("")
  const [error, setError] = useState("")

  useEffect(() => {
    request<Identities>("/user/me/identities")
      .then(setAccounts)
      .catch((err) => setError(errorText(err)))
  }, [])

  const run = async (name: string, action: () => Promise<void>) => {
    setBusy(name)
    setError("")
    try {
      await action()
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy("")
    }
  }

  const disconnect = ({ provider }: Identity) =>
    run(provider, async () => {
      await request(`/user/me/identities/${provider}`, { method: "DELETE" })
      setRemoved(true)
      setAccounts(await request<Identities>("/user/me/identities"))
    })

  const replaceKeys = () =>
    run("keys", async () => {
      const teams = await request<Team[]>("/user/me/teams")
      for (const { slug } of teams) {
        await request("/user/me/rotate-secret-key", {
          method: "PATCH",
          team: slug,
        })
      }
      setKeysReplaced(true)
    })

  return (
    <SignedOutPage
      title="Are these all yours?"
      description="Each of these accounts can sign in to your Portr account."
    >
      {accounts && (
        <ul className="mt-8 divide-y rounded-xl border">
          {accounts.data.map((account) => (
            <li
              key={account.provider}
              className="flex items-center gap-3 py-3 pr-3 pl-4"
            >
              <span className="shrink-0 [&_svg]:size-5">
                {account.provider === "github" ? <Github /> : <GoogleLogo />}
              </span>
              <span className="min-w-0 flex-1">
                <span className="block font-medium">
                  {providerName(account.provider)}
                </span>
                <span className="block truncate text-sm text-muted-foreground">
                  {account.name || account.email}
                </span>
              </span>
              {accounts.can_disconnect && (
                <Button
                  variant="outline"
                  disabled={!!busy}
                  onClick={() => void disconnect(account)}
                >
                  {busy === account.provider && (
                    <LoaderCircle className="animate-spin" />
                  )}
                  This isn’t me
                </Button>
              )}
            </li>
          ))}
        </ul>
      )}
      {removed && (
        <div role="status" className="mt-6 rounded-xl border p-4">
          <p className="font-medium">
            {keysReplaced
              ? "Your secret keys are new"
              : "That account can’t sign in any more"}
          </p>
          <p className="mt-1 text-sm text-muted-foreground">
            {keysReplaced
              ? "Sign the Portr client in again on your own machines."
              : "Whoever used it may still have your secret key, which opens tunnels as you. A new key stops the old one."}
          </p>
          {!keysReplaced && (
            <Button
              variant="outline"
              className="mt-3"
              disabled={!!busy}
              onClick={() => void replaceKeys()}
            >
              {busy === "keys" && <LoaderCircle className="animate-spin" />}
              Get a new secret key
            </Button>
          )}
        </div>
      )}
      {error && (
        <p role="alert" className="mt-4 text-sm text-destructive">
          {error}
        </p>
      )}
      <Button
        size="lg"
        className="mt-6 w-full"
        disabled={!!busy}
        onClick={() => openPage(readNext() ?? "/")}
      >
        Continue
      </Button>
    </SignedOutPage>
  )
}
