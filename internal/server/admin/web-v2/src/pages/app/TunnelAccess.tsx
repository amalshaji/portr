import { useCallback, useEffect, useState } from "react"
import { useParams } from "react-router-dom"
import { Globe2, Users } from "lucide-react"
import { toast } from "sonner"
import Panel from "@/components/Panel"
import { Button } from "@/components/ui/button"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { useReservedDomains } from "@/hooks/use-reserved-domains"
import { errorText, request } from "@/lib/request"
import { useCanManage } from "@/lib/store"
import { cn } from "@/lib/utils"
import type { ReservedSubdomain, TunnelAccess as Access } from "@/types"

const kinds = [
  {
    value: "public" as const,
    title: "Anyone with the link",
    description: "Visitors don’t need to sign in.",
    short: "Anyone",
    icon: Globe2,
  },
  {
    value: "team" as const,
    title: "Only people in this team",
    description: "Visitors sign in to Portr first.",
    short: "Team only",
    icon: Users,
  },
]

// Radix selects cannot have an empty value.
const SAME = "same"

export default function TunnelAccess() {
  const { team = "" } = useParams<{ team: string }>()
  const canManage = useCanManage()
  const names = useReservedDomains(team)
  const [access, setAccess] = useState<Access | null>(null)
  const [error, setError] = useState("")
  /** What is being saved: the team's rule or a subdomain. */
  const [saving, setSaving] = useState<string | null>(null)

  const load = useCallback(async () => {
    setError("")
    try {
      const loaded = await request<{ tunnel_access: Access }>(
        "/team/tunnel-access",
        { team },
      )
      setAccess(loaded.tunnel_access)
    } catch (err) {
      setError(errorText(err))
    }
  }, [team])

  useEffect(() => {
    void load()
  }, [load])

  const saveTeam = async (next: Access) => {
    const previous = access
    setAccess(next)
    setSaving("team")
    try {
      await request("/team/tunnel-access", {
        method: "PATCH",
        team,
        body: { tunnel_access: next },
      })
      toast.success("Tunnel access saved")
    } catch (err) {
      setAccess(previous)
      toast.error(errorText(err))
    } finally {
      setSaving(null)
    }
  }

  const saveName = async (
    subdomain: string,
    next: ReservedSubdomain["access"],
  ) => {
    setSaving(`name:${subdomain}`)
    try {
      await names.setAccess(subdomain, next)
      toast.success(`${subdomain} saved`)
    } catch (err) {
      toast.error(errorText(err))
    } finally {
      setSaving(null)
    }
  }

  return (
    <div className="max-w-3xl space-y-6">
      <Panel
        title="Who can open your tunnels"
        description="This covers every HTTP tunnel your team starts. TCP tunnels aren’t covered: anyone with the address can reach them."
        flush
      >
        {error ? (
          <div className="flex flex-col items-center gap-3 px-5 py-10 text-center">
            <p className="text-sm text-muted-foreground">{error}</p>
            <Button variant="outline" onClick={() => void load()}>
              Try again
            </Button>
          </div>
        ) : access === null ? (
          <div className="space-y-4 p-5">
            <Skeleton className="h-10 w-full" />
            <Skeleton className="h-10 w-full" />
          </div>
        ) : (
          <fieldset
            disabled={!canManage || saving === "team"}
            className="divide-y"
          >
            <legend className="sr-only">Who can open your tunnels</legend>
            {kinds.map(({ value, title, description, icon: Icon }) => (
              <label
                key={value}
                className={cn(
                  "flex items-center gap-4 px-5 py-4",
                  canManage && "cursor-pointer hover:bg-subtle",
                )}
              >
                <Icon
                  className="size-4 shrink-0 text-muted-foreground"
                  aria-hidden="true"
                />
                <span className="flex-1">
                  <span className="block font-medium">{title}</span>
                  <span className="block text-sm text-muted-foreground">
                    {description}
                  </span>
                </span>
                <input
                  type="radio"
                  name="tunnel-access"
                  className="size-4 accent-foreground"
                  checked={access === value}
                  onChange={() => void saveTeam(value)}
                />
              </label>
            ))}
          </fieldset>
        )}
        <p className="border-t px-5 py-3 text-sm text-muted-foreground">
          {canManage ? (
            <>
              To put a password on one tunnel, start it with{" "}
              <code className="text-[13px] whitespace-nowrap text-foreground">--basic-auth</code>.
            </>
          ) : (
            "Only team admins can change who can open tunnels."
          )}
        </p>
      </Panel>

      <Panel
        title="Different rule for one subdomain"
        description="If your tunnels are team only, a webhook sender like Razorpay can’t sign in. Set the subdomain it uses to Anyone, and the rest stay private."
        flush
      >
        {names.loading ? (
          <div className="p-5">
            <Skeleton className="h-8 w-full" />
          </div>
        ) : names.loadError ? (
          <div className="flex flex-col items-center gap-3 px-5 py-10 text-center">
            <p className="text-sm text-muted-foreground">{names.loadError}</p>
            <Button
              variant="outline"
              onClick={() => void names.loadReservations()}
            >
              Try again
            </Button>
          </div>
        ) : names.reservations.length === 0 ? (
          <p className="px-5 py-8 text-center text-muted-foreground">
            Reserve a subdomain to give it its own rule.
          </p>
        ) : (
          <ul className="divide-y">
            {names.reservations.map(({ subdomain, access: own }) => (
              <li
                key={subdomain}
                className="flex items-center gap-3 py-2.5 pr-3 pl-5"
              >
                <p className="min-w-0 flex-1 truncate font-medium">
                  {subdomain}
                  <span className="font-normal text-muted-foreground">
                    .{names.baseDomain}
                  </span>
                </p>
                <Select
                  disabled={!canManage || saving === `name:${subdomain}`}
                  value={own || SAME}
                  onValueChange={(next) =>
                    void saveName(subdomain, next === SAME ? "" : (next as Access))
                  }
                >
                  <SelectTrigger
                    aria-label={`Access for ${subdomain}`}
                    className="w-40 shrink-0"
                  >
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectItem value={SAME}>Same as team</SelectItem>
                    {kinds.map(({ value, short }) => (
                      <SelectItem key={value} value={value}>
                        {short}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </li>
            ))}
          </ul>
        )}
      </Panel>
    </div>
  )
}
