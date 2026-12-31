import { useCallback, useEffect, useState, type FormEvent } from "react"
import { useParams } from "react-router-dom"
import { LoaderCircle, Plus, Trash2, UserPlus } from "lucide-react"
import { toast } from "sonner"
import Command from "@/components/Command"
import NeedsTeamPlan from "@/components/NeedsTeamPlan"
import Panel from "@/components/Panel"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"
import { Switch } from "@/components/ui/switch"
import { useTeamPlan } from "@/hooks/use-team-plan"
import { errorText, request } from "@/lib/request"
import { useCanManage, useUserStore } from "@/lib/store"

interface TeamDomain {
  id: number
  domain: string
  txt_record: string
  verified: boolean
}

interface Settings {
  enabled: boolean
  domains: TeamDomain[]
}

const API = "/team/auto-signup"

/** On hosted servers, each team lets people join by its own domains. */
export default function TeamAutoSignup() {
  const { team = "" } = useParams<{ team: string }>()
  const currentUser = useUserStore((state) => state.currentUser)
  const canManage = useCanManage()
  const plan = useTeamPlan(team)?.plan
  const [settings, setSettings] = useState<Settings | null>(null)
  const [loadError, setLoadError] = useState("")
  const [adding, setAdding] = useState(false)
  const [draft, setDraft] = useState("")
  /** What is being changed: the switch, the new domain or a domain's id. */
  const [busy, setBusy] = useState<"switch" | "new" | number | null>(null)
  const [error, setError] = useState<{
    at: "switch" | "new" | number
    text: string
  } | null>(null)

  const load = useCallback(async () => {
    setLoadError("")
    try {
      setSettings(await request<Settings>(API, { team }))
    } catch (err) {
      setLoadError(errorText(err))
    }
  }, [team])

  useEffect(() => {
    if (!canManage) return
    setSettings(null)
    void load()
  }, [canManage, load])

  const run = async (
    at: "switch" | "new" | number,
    action: () => Promise<void>,
  ) => {
    setBusy(at)
    setError(null)
    try {
      await action()
    } catch (err) {
      setError({ at, text: errorText(err) })
    } finally {
      setBusy(null)
    }
  }

  const change = (next: (settings: Settings) => Settings) =>
    setSettings((was) => was && next(was))

  const setEnabled = (enabled: boolean) =>
    run("switch", async () => {
      setSettings(
        await request<Settings>(API, {
          method: "PATCH",
          team,
          body: { enabled },
        }),
      )
      toast.success(enabled ? "Auto signup is on" : "Auto signup is off")
    })

  const add = (event: FormEvent) => {
    event.preventDefault()
    void run("new", async () => {
      const added = await request<TeamDomain>(`${API}/domains`, {
        method: "POST",
        team,
        body: { domain: draft.trim() },
      })
      change((was) => ({ ...was, domains: [...was.domains, added] }))
      setAdding(false)
      setDraft("")
    })
  }

  const verify = ({ id, domain }: TeamDomain) =>
    run(id, async () => {
      const checked = await request<TeamDomain>(`${API}/domains/${id}/verify`, {
        method: "POST",
        team,
      })
      change((was) => ({
        ...was,
        domains: was.domains.map((one) => (one.id === id ? checked : one)),
      }))
      toast.success(`${domain} verified`)
    })

  const remove = ({ id, domain }: TeamDomain) =>
    run(id, async () => {
      await request(`${API}/domains/${id}`, { method: "DELETE", team })
      change((was) => ({
        ...was,
        domains: was.domains.filter((one) => one.id !== id),
      }))
      toast.success(`${domain} removed`)
    })

  if (currentUser && !canManage) {
    return (
      <p className="text-muted-foreground">
        Only team admins can change auto signup.
      </p>
    )
  }
  if (plan?.id === "solo") {
    return (
      <NeedsTeamPlan title="Let teammates join by themselves">
        People with an email on a domain you trust can join without an invite.
        This comes with the Team plan.
      </NeedsTeamPlan>
    )
  }
  if (loadError) {
    return (
      <div className="max-w-3xl space-y-3 py-12 text-center">
        <p className="font-medium">Auto signup settings could not be loaded.</p>
        <p className="text-sm text-muted-foreground">{loadError}</p>
        <Button type="button" variant="outline" onClick={() => void load()}>
          Retry
        </Button>
      </div>
    )
  }
  if (!settings) {
    return (
      <div className="max-w-3xl space-y-3">
        <Skeleton className="h-4 w-72" />
        <Skeleton className="h-56 w-full rounded-xl" />
      </div>
    )
  }

  const { enabled, domains } = settings
  const verified = domains.some((domain) => domain.verified)
  const showNew = adding || domains.length === 0
  const problem = (at: "switch" | "new" | number) =>
    error?.at === at && (
      <p role="alert" className="text-sm text-destructive">
        {error.text}
      </p>
    )

  return (
    <div className="max-w-3xl space-y-6">
      <p className="text-muted-foreground">
        People with an email on a trusted domain can join{" "}
        {currentUser?.team?.name ?? team} as members without an invite. They
        prove it with a Google Workspace account on that domain, or a code sent
        to that address.
        {plan &&
          ` They count towards the ${plan.max_people} people in your plan.`}
      </p>

      <Panel
        icon={<UserPlus />}
        title="Trusted domains"
        action={
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="h-9"
            disabled={showNew}
            onClick={() => setAdding(true)}
          >
            <Plus />
            Add domain
          </Button>
        }
      >
        <div className="space-y-2">
          <div className="flex min-h-9 flex-wrap items-center gap-x-3 gap-y-1">
            <Switch
              id="team-auto-signup"
              checked={enabled}
              disabled={busy === "switch" || (!enabled && !verified)}
              onCheckedChange={(next) => void setEnabled(next)}
            />
            <Label htmlFor="team-auto-signup">Enable auto signup</Label>
          </div>
          {!verified && (
            <p className="text-sm text-muted-foreground">
              {enabled
                ? "Nobody can join this way until a domain is verified."
                : "Verify a domain to turn on auto signup."}
            </p>
          )}
          {problem("switch")}
        </div>

        {domains.map((domain) => (
          <div key={domain.id} className="space-y-3">
            <Label htmlFor={`team-domain-${domain.id}`}>Domain</Label>
            <div className="flex gap-2">
              <Input
                id={`team-domain-${domain.id}`}
                readOnly
                value={domain.domain}
              />
              {domain.verified ? (
                <span className="flex items-center px-3 text-sm font-medium">
                  Verified
                </span>
              ) : (
                <Button
                  type="button"
                  variant="outline"
                  aria-label={`Verify ${domain.domain}`}
                  disabled={busy === domain.id}
                  onClick={() => void verify(domain)}
                >
                  {busy === domain.id && (
                    <LoaderCircle className="animate-spin" />
                  )}
                  Verify
                </Button>
              )}
              <Button
                type="button"
                variant="ghost"
                size="icon"
                className="text-muted-foreground"
                aria-label={`Remove ${domain.domain}`}
                disabled={busy === domain.id}
                onClick={() => void remove(domain)}
              >
                <Trash2 />
              </Button>
            </div>
            {!domain.verified && (
              <div className="space-y-2">
                <p className="text-sm text-muted-foreground">
                  Prove you own it: add this TXT record to {domain.domain}, then
                  verify. Keep it there, because Portr checks it every day.
                </p>
                <Command
                  command={domain.txt_record}
                  copyLabel={`Copy the TXT record for ${domain.domain}`}
                />
              </div>
            )}
            {problem(domain.id)}
          </div>
        ))}

        {showNew && (
          <form onSubmit={add} noValidate className="space-y-3">
            <Label htmlFor="team-domain-new">Domain</Label>
            <div className="flex gap-2">
              <Input
                id="team-domain-new"
                placeholder="example.com"
                autoCapitalize="none"
                autoComplete="off"
                spellCheck={false}
                autoFocus={adding}
                value={draft}
                aria-invalid={error?.at === "new" ? true : undefined}
                onChange={(event) => {
                  setDraft(event.target.value)
                  setError(null)
                }}
              />
              <Button
                type="submit"
                variant="outline"
                disabled={!draft.trim() || busy === "new"}
              >
                {busy === "new" && <LoaderCircle className="animate-spin" />}
                Add
              </Button>
              {domains.length > 0 && (
                <Button
                  type="button"
                  variant="ghost"
                  size="icon"
                  className="text-muted-foreground"
                  aria-label="Remove new domain"
                  onClick={() => {
                    setAdding(false)
                    setDraft("")
                    setError(null)
                  }}
                >
                  <Trash2 />
                </Button>
              )}
            </div>
            {problem("new")}
          </form>
        )}
      </Panel>
    </div>
  )
}
