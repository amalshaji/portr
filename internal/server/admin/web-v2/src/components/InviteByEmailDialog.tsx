import { useState, type FormEvent } from "react"
import { LoaderCircle } from "lucide-react"
import { toast } from "sonner"
import RoleSelect, { type Role } from "@/components/RoleSelect"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { errorText, request } from "@/lib/request"

/** Hosted servers invite people by email instead of making their accounts. */
export default function InviteByEmailDialog({
  team,
  teamName,
  room,
  open,
  onOpenChange,
  onInvited,
}: {
  team: string
  teamName: string
  /** How many more people the plan allows, or null if that is not known. */
  room: number | null
  open: boolean
  onOpenChange: (open: boolean) => void
  onInvited: () => void
}) {
  const [email, setEmail] = useState("")
  const [role, setRole] = useState<Role>("member")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)
  const full = room !== null && room <= 0

  const invite = async (event: FormEvent) => {
    event.preventDefault()
    if (!email.trim()) {
      setError("Enter a full email address.")
      return
    }
    setBusy(true)
    setError("")
    try {
      const invited = await request<{ email: string }>("/team/invites", {
        method: "POST",
        team,
        body: { email: email.trim(), role },
      })
      toast.success(`Invite sent to ${invited.email}`)
      setEmail("")
      setRole("member")
      onOpenChange(false)
      onInvited()
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog
      open={open}
      onOpenChange={(next) => {
        onOpenChange(next)
        setError("")
      }}
    >
      <DialogContent>
        <form onSubmit={invite} noValidate className="space-y-5">
          <DialogHeader>
            <DialogTitle className="[overflow-wrap:anywhere]">
              Invite to {teamName}
            </DialogTitle>
            <DialogDescription>
              {full
                ? "Your plan is full. Remove someone or cancel an invite first."
                : `They get a link by email.${
                    room === null
                      ? ""
                      : ` Your plan has room for ${room} more ${room === 1 ? "person" : "people"}, so the price stays the same.`
                  }`}
            </DialogDescription>
          </DialogHeader>
          <div className="space-y-2">
            <div className="flex gap-3">
              <div className="min-w-0 flex-1 space-y-2">
                <Label htmlFor="invite-email">Email</Label>
                <Input
                  id="invite-email"
                  type="email"
                  autoComplete="off"
                  disabled={full}
                  value={email}
                  aria-invalid={error ? true : undefined}
                  aria-describedby={error ? "invite-error" : undefined}
                  onChange={(event) => {
                    setEmail(event.target.value)
                    setError("")
                  }}
                />
              </div>
              <div className="space-y-2">
                <Label htmlFor="invite-role">Role</Label>
                <RoleSelect
                  id="invite-role"
                  value={role}
                  disabled={full}
                  onChange={setRole}
                />
              </div>
            </div>
            {error && (
              <p
                id="invite-error"
                role="alert"
                className="text-sm text-destructive"
              >
                {error}
              </p>
            )}
          </div>
          <DialogFooter>
            <Button type="submit" disabled={busy || full}>
              {busy && <LoaderCircle className="animate-spin" />}
              Send invite
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
