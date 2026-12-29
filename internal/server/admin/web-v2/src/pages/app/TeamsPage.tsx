import { useEffect, useState, type FormEvent } from "react"
import { LoaderCircle, MoreHorizontal, Search } from "lucide-react"
import { toast } from "sonner"
import DateField from "@/components/DateField"
import Panel from "@/components/Panel"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Pagination } from "@/components/ui/pagination"
import { Skeleton } from "@/components/ui/skeleton"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { Textarea } from "@/components/ui/textarea"
import { errorText, request } from "@/lib/request"
import { useUserStore } from "@/lib/store"
import NotFound from "@/pages/NotFound"
import type { StaffTeam } from "@/types"

const teamsPerPage = 20

type Action = { kind: "suspend" | "reason" | "unsuspend"; team: StaffTeam }

const matches = (team: StaffTeam, search: string) =>
  [team.name, team.slug].some((text) => text.toLowerCase().includes(search))

/** Every team on a hosted server, for the people who run it. */
export default function TeamsPage() {
  const currentUser = useUserStore((state) => state.currentUser)
  const setCurrentUser = useUserStore((state) => state.setCurrentUser)
  const isStaff = currentUser?.user.is_superuser ?? false
  const [teams, setTeams] = useState<StaffTeam[] | null>(null)
  const [loadError, setLoadError] = useState("")
  const [search, setSearch] = useState("")
  const [page, setPage] = useState(1)
  const [action, setAction] = useState<Action | null>(null)

  const load = () => {
    setLoadError("")
    request<StaffTeam[]>("/team/")
      .then(setTeams)
      .catch((err) => setLoadError(errorText(err)))
  }

  useEffect(() => {
    if (isStaff) load()
  }, [isStaff])

  if (!currentUser) return null
  if (!isStaff) return <NotFound />

  // Suspended teams come first, because they are the ones to come back to.
  const found = (teams ?? [])
    .filter((team) => matches(team, search.trim().toLowerCase()))
    .sort(
      (a, b) => Number(Boolean(b.suspended_at)) - Number(Boolean(a.suspended_at)),
    )
  const shown = found.slice((page - 1) * teamsPerPage, page * teamsPerPage)

  const onDone = (changed: StaffTeam) => {
    setTeams(
      (all) => all?.map((team) => (team.id === changed.id ? changed : team)) ?? null,
    )
    // The notice above the page follows at once if this is the open team.
    if (currentUser.team?.id === changed.id) {
      setCurrentUser({
        ...currentUser,
        team: { ...currentUser.team, suspended: Boolean(changed.suspended_at) },
      })
    }
    setAction(null)
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-muted-foreground">
          {teams
            ? `${teams.length} ${teams.length === 1 ? "team" : "teams"} on this server`
            : "Every team on this server"}
        </p>
        <div className="relative w-full sm:w-64">
          <Search
            aria-hidden="true"
            className="absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground"
          />
          <Input
            type="search"
            aria-label="Search teams"
            placeholder="Name or address"
            className="pl-8"
            value={search}
            onChange={(event) => {
              setSearch(event.target.value)
              setPage(1)
            }}
          />
        </div>
      </div>

      <Panel flush>
        {loadError ? (
          <div className="px-6 py-14 text-center">
            <p className="font-medium">Teams could not be loaded</p>
            <p className="mt-1 text-sm text-muted-foreground">{loadError}</p>
            <Button variant="outline" className="mt-4" onClick={load}>
              Try again
            </Button>
          </div>
        ) : teams && shown.length === 0 ? (
          <p className="px-6 py-14 text-center text-muted-foreground">
            No team matches “{search.trim()}”.
          </p>
        ) : (
          <Table aria-label={teams ? "Teams" : "Loading teams"}>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead>Team</TableHead>
                <TableHead>Status</TableHead>
                <TableHead className="w-12">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {!teams &&
                Array.from({ length: 5 }).map((_, index) => (
                  <TableRow key={index}>
                    <TableCell className="h-15 w-full">
                      <Skeleton className="h-4 w-full max-w-44" />
                    </TableCell>
                    <TableCell>
                      <Skeleton className="h-4 w-16" />
                    </TableCell>
                    <TableCell />
                  </TableRow>
                ))}
              {shown.map((team) => (
                <TeamRow key={team.id} team={team} onAction={setAction} />
              ))}
            </TableBody>
          </Table>
        )}
      </Panel>

      {found.length > teamsPerPage && (
        <div className="flex justify-end">
          <Pagination
            count={found.length}
            perPage={teamsPerPage}
            currentPage={page}
            onPageChange={setPage}
          />
        </div>
      )}

      {action && action.kind !== "unsuspend" && (
        <SuspendDialog
          team={action.team}
          onDone={onDone}
          onClose={() => setAction(null)}
        />
      )}
      {action?.kind === "unsuspend" && (
        <UnsuspendDialog
          team={action.team}
          onDone={onDone}
          onClose={() => setAction(null)}
        />
      )}
    </div>
  )
}

function TeamRow({
  team,
  onAction,
}: {
  team: StaffTeam
  onAction: (action: Action) => void
}) {
  return (
    <TableRow>
      <TableCell className="h-15 w-full max-w-0">
        <span className="block truncate font-medium">{team.name}</span>
        <span className="block truncate text-muted-foreground">
          {team.slug}
        </span>
        {team.suspended_reason && (
          <span className="mt-1 block whitespace-normal text-muted-foreground [overflow-wrap:anywhere]">
            Reason: {team.suspended_reason}
          </span>
        )}
      </TableCell>
      <TableCell>
        {team.suspended_at ? (
          <>
            <span className="block text-destructive">Suspended</span>
            <DateField date={team.suspended_at} format="D MMM YYYY" />
          </>
        ) : (
          <span className="text-muted-foreground">Active</span>
        )}
      </TableCell>
      <TableCell>
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button
              variant="ghost"
              size="icon"
              className="text-muted-foreground"
              aria-label={`More for ${team.name}`}
            >
              <MoreHorizontal />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end">
            {team.suspended_at ? (
              <>
                <DropdownMenuItem
                  onSelect={() => onAction({ kind: "reason", team })}
                >
                  Change the reason
                </DropdownMenuItem>
                <DropdownMenuItem
                  onSelect={() => onAction({ kind: "unsuspend", team })}
                >
                  Lift the suspension
                </DropdownMenuItem>
              </>
            ) : (
              <DropdownMenuItem
                variant="destructive"
                onSelect={() => onAction({ kind: "suspend", team })}
              >
                Suspend team
              </DropdownMenuItem>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      </TableCell>
    </TableRow>
  )
}

interface DialogProps {
  team: StaffTeam
  onDone: (changed: StaffTeam) => void
  onClose: () => void
}

function SuspendDialog({ team, onDone, onClose }: DialogProps) {
  const suspended = Boolean(team.suspended_at)
  const [reason, setReason] = useState(team.suspended_reason ?? "")
  const [error, setError] = useState("")
  const [saving, setSaving] = useState(false)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (!reason.trim()) return setError("Write down why.")
    setSaving(true)
    try {
      const changed = await request<StaffTeam>("/team/suspend", {
        method: "POST",
        body: { slug: team.slug, reason: reason.trim() },
      })
      toast.success(suspended ? "Reason changed" : `${team.name} suspended`)
      onDone(changed)
    } catch (err) {
      setError(errorText(err))
      setSaving(false)
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !saving && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle className="[overflow-wrap:anywhere]">
            {suspended ? "Change the reason" : `Suspend ${team.name}?`}
          </DialogTitle>
          <DialogDescription>
            {suspended
              ? `${team.name} stays suspended.`
              : "Its tunnels close within about 10 seconds and its subscription is cancelled. Members can still sign in, and nothing is deleted."}
          </DialogDescription>
        </DialogHeader>
        <form onSubmit={submit} noValidate className="space-y-4">
          <div className="space-y-2">
            <Label htmlFor="suspend-reason">Reason</Label>
            <Textarea
              id="suspend-reason"
              maxLength={500}
              placeholder="Phishing page at name.portr.space"
              value={reason}
              aria-invalid={error ? true : undefined}
              aria-describedby="suspend-reason-hint"
              onChange={(event) => {
                setReason(event.target.value)
                setError("")
              }}
            />
            <p
              id="suspend-reason-hint"
              role={error ? "alert" : undefined}
              className={
                error
                  ? "text-sm text-destructive"
                  : "text-sm text-muted-foreground"
              }
            >
              {error || "Only staff can see this."}
            </p>
          </div>
          <DialogFooter>
            <Button
              type="button"
              variant="outline"
              disabled={saving}
              onClick={onClose}
            >
              Cancel
            </Button>
            <Button
              type="submit"
              variant={suspended ? "default" : "destructive"}
              disabled={saving}
            >
              {saving && <LoaderCircle className="animate-spin" />}
              {suspended ? "Save" : "Suspend team"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

function UnsuspendDialog({ team, onDone, onClose }: DialogProps) {
  const [saving, setSaving] = useState(false)

  const unsuspend = async () => {
    setSaving(true)
    try {
      const changed = await request<StaffTeam>("/team/unsuspend", {
        method: "POST",
        body: { slug: team.slug },
      })
      toast.success(`${team.name} can open tunnels again`)
      onDone(changed)
    } catch (err) {
      toast.error(errorText(err))
      setSaving(false)
    }
  }

  return (
    <AlertDialog open onOpenChange={(open) => !open && !saving && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle className="[overflow-wrap:anywhere]">
            Lift the suspension of {team.name}?
          </AlertDialogTitle>
          <AlertDialogDescription>
            It can open tunnels again if it still has paid time. Its
            subscription does not come back by itself, so the owner has to
            subscribe again.
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={saving}>Cancel</AlertDialogCancel>
          <AlertDialogAction
            disabled={saving}
            onClick={(event) => {
              event.preventDefault()
              void unsuspend()
            }}
          >
            {saving && <LoaderCircle className="animate-spin" />}
            Lift the suspension
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
