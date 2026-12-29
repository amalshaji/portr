import { useEffect, useState, type FormEvent } from "react"
import { useParams } from "react-router-dom"
import { LoaderCircle } from "lucide-react"
import { toast } from "sonner"
import DeleteTeam from "@/components/DeleteTeam"
import Panel from "@/components/Panel"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import { Skeleton } from "@/components/ui/skeleton"
import { useTeamPlan } from "@/hooks/use-team-plan"
import { errorText, request } from "@/lib/request"
import { useCanManage, useUserStore } from "@/lib/store"
import type { Team } from "@/types"

function TeamName({ team }: { team: Team }) {
  const [name, setName] = useState(team.name)
  const [error, setError] = useState("")
  const [saving, setSaving] = useState(false)

  const save = async (event: FormEvent) => {
    event.preventDefault()
    setSaving(true)
    setError("")
    try {
      const saved = await request<{ name: string }>("/team/", {
        method: "PATCH",
        team: team.slug,
        body: { name: name.trim() },
      })
      setName(saved.name)
      const { currentUser, setCurrentUser } = useUserStore.getState()
      if (currentUser?.team?.id === team.id) {
        setCurrentUser({
          ...currentUser,
          team: { ...currentUser.team, name: saved.name },
        })
      }
      toast.success("Team name saved")
    } catch (err) {
      setError(errorText(err))
    } finally {
      setSaving(false)
    }
  }

  return (
    <Panel
      title="Team name"
      description={`Your team’s address is ${window.location.host}/${team.slug}`}
    >
      <form onSubmit={save} noValidate className="space-y-2">
        <div className="flex gap-2">
          <Input
            aria-label="Team name"
            aria-invalid={error ? true : undefined}
            autoComplete="off"
            value={name}
            onChange={(event) => {
              setName(event.target.value)
              setError("")
            }}
          />
          <Button
            type="submit"
            disabled={saving || !name.trim() || name.trim() === team.name}
          >
            {saving && <LoaderCircle className="animate-spin" />}
            Save name
          </Button>
        </div>
        {error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )}
      </form>
    </Panel>
  )
}

type TcpAccess = "everyone" | "admins"

function TcpTunnels({ team, hosted }: { team: string; hosted: boolean }) {
  const [access, setAccess] = useState<TcpAccess | null>(null)
  const [error, setError] = useState("")
  const [saving, setSaving] = useState(false)

  useEffect(() => {
    let current = true
    request<{ tcp_access: TcpAccess }>("/team/tunnel-access", { team })
      .then((loaded) => current && setAccess(loaded.tcp_access))
      .catch((err) => current && setError(errorText(err)))
    return () => {
      current = false
    }
  }, [team])

  const save = async (next: TcpAccess) => {
    const previous = access
    setAccess(next)
    setSaving(true)
    setError("")
    try {
      await request("/team/tunnel-access", {
        method: "PATCH",
        team,
        body: { tcp_access: next },
      })
      toast.success("TCP access saved")
    } catch (err) {
      setAccess(previous)
      setError(errorText(err))
    } finally {
      setSaving(false)
    }
  }

  return (
    <>
      {access ? (
        <Select
          value={access}
          disabled={saving}
          onValueChange={(next) => void save(next as TcpAccess)}
        >
          <SelectTrigger
            aria-label="Who can open TCP tunnels"
            className="w-full max-w-sm"
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="everyone">Everyone in the team</SelectItem>
            <SelectItem value="admins">
              {hosted ? "Owner and admins" : "Only admins"}
            </SelectItem>
          </SelectContent>
        </Select>
      ) : (
        !error && <Skeleton className="h-8 w-full max-w-sm" />
      )}
      {access === "everyone" && (
        <p className="text-sm text-muted-foreground">
          If you limit it, TCP tunnels that members have open close within a few
          seconds.
        </p>
      )}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
    </>
  )
}

export default function General() {
  const { team: slug = "" } = useParams<{ team: string }>()
  const currentUser = useUserStore((state) => state.currentUser)
  const hosted = useUserStore((state) => state.authConfig?.hosted ?? false)
  const canManage = useCanManage()
  const plan = useTeamPlan(slug)?.plan
  const team = currentUser?.team

  if (!currentUser || team?.slug !== slug) {
    return (
      <div className="max-w-3xl space-y-6">
        <Skeleton className="h-36 w-full rounded-xl" />
        <Skeleton className="h-36 w-full rounded-xl" />
      </div>
    )
  }
  if (!canManage) {
    return (
      <p className="text-muted-foreground">
        Only team admins can change team settings.
      </p>
    )
  }

  return (
    <div className="max-w-3xl space-y-6">
      <TeamName key={team.id} team={team} />
      <Panel
        title="Who can open TCP tunnels"
        description="TCP reaches databases and machines directly, so you may want to limit it."
      >
        {plan?.id === "solo" ? (
          <p className="text-sm text-muted-foreground">
            You’re the only person in this team. This setting matters once
            you’re on the Team plan and invite others.
          </p>
        ) : (
          <TcpTunnels key={slug} team={slug} hosted={hosted} />
        )}
      </Panel>
      {hosted && currentUser.role === "owner" && <DeleteTeam team={team} />}
    </div>
  )
}
