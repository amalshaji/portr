import { useState, type FormEvent } from "react"
import { LoaderCircle } from "lucide-react"
import Panel from "@/components/Panel"
import {
  AlertDialog,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { openPage } from "@/lib/next"
import { errorText, request } from "@/lib/request"
import type { Team } from "@/types"

/** For the owner of a hosted team. The name has to be typed to confirm. */
export default function DeleteTeam({ team }: { team: Team }) {
  const [open, setOpen] = useState(false)
  const [typed, setTyped] = useState("")
  const [error, setError] = useState("")
  const [deleting, setDeleting] = useState(false)

  const remove = async (event: FormEvent) => {
    event.preventDefault()
    setDeleting(true)
    setError("")
    try {
      await request("/team/", {
        method: "DELETE",
        team: team.slug,
        body: { name: typed.trim() },
      })
      openPage("/")
    } catch (err) {
      setError(errorText(err))
      setDeleting(false)
    }
  }

  return (
    <Panel
      danger
      title="Delete team"
      description="Closes every tunnel, stops every secret key and stops billing. The team’s data is deleted after 30 days."
    >
      <Button variant="destructive" onClick={() => setOpen(true)}>
        Delete team
      </Button>
      <AlertDialog
        open={open}
        onOpenChange={(next) => {
          if (deleting) return
          setOpen(next)
          setTyped("")
          setError("")
        }}
      >
        <AlertDialogContent>
          <form onSubmit={remove} noValidate className="grid gap-4">
            <AlertDialogHeader>
              <AlertDialogTitle className="[overflow-wrap:anywhere]">
                Delete {team.name}?
              </AlertDialogTitle>
              <AlertDialogDescription>
                Everyone in the team loses access, and its tunnels close at
                once. You can’t undo this yourself.
              </AlertDialogDescription>
            </AlertDialogHeader>
            <div className="space-y-2">
              <Label htmlFor="delete-team-name" className="block leading-5">
                Type{" "}
                <span className="font-semibold [overflow-wrap:anywhere]">
                  {team.name}
                </span>{" "}
                to confirm
              </Label>
              <Input
                id="delete-team-name"
                autoComplete="off"
                value={typed}
                aria-invalid={error ? true : undefined}
                onChange={(event) => {
                  setTyped(event.target.value)
                  setError("")
                }}
              />
              {error && (
                <p role="alert" className="text-sm text-destructive">
                  {error}
                </p>
              )}
            </div>
            <AlertDialogFooter>
              <AlertDialogCancel type="button" disabled={deleting}>
                Cancel
              </AlertDialogCancel>
              <Button
                type="submit"
                variant="destructive"
                disabled={deleting || typed.trim() !== team.name}
              >
                {deleting && <LoaderCircle className="animate-spin" />}
                Delete team
              </Button>
            </AlertDialogFooter>
          </form>
        </AlertDialogContent>
      </AlertDialog>
    </Panel>
  )
}
