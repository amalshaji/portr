import { useState } from "react"
import { LoaderCircle } from "lucide-react"
import { Button } from "@/components/ui/button"
import { errorText } from "@/lib/request"
import type { OpenTeam } from "./NewTeam"

/** Teams that take anyone with an address on their domain. */
export default function OpenTeams({
  teams,
  onJoin,
}: {
  teams: OpenTeam[]
  onJoin: (team: OpenTeam) => Promise<void>
}) {
  const [joining, setJoining] = useState<number | null>(null)
  const [error, setError] = useState("")

  const join = async (team: OpenTeam) => {
    setJoining(team.id)
    setError("")
    try {
      await onJoin(team)
    } catch (err) {
      setError(errorText(err))
    } finally {
      setJoining(null)
    }
  }

  return (
    <section aria-label="Teams you can join" className="mt-8">
      <ul className="divide-y rounded-xl border">
        {teams.map((team) => (
          <li key={team.id} className="flex items-center gap-3 py-3 pr-3 pl-4">
            <span className="min-w-0 flex-1 truncate font-medium">
              {team.name}
            </span>
            <Button
              variant="outline"
              aria-label={`Join ${team.name}`}
              disabled={joining !== null}
              onClick={() => void join(team)}
            >
              {joining === team.id && <LoaderCircle className="animate-spin" />}
              Join
            </Button>
          </li>
        ))}
      </ul>
      {error && (
        <p role="alert" className="mt-2 text-sm text-destructive">
          {error}
        </p>
      )}
    </section>
  )
}
