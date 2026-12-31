import { LoaderCircle } from "lucide-react"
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
import type { ReservedSubdomain } from "@/types"

interface ReleaseReservationDialogProps {
  reservation: ReservedSubdomain | null
  baseDomain: string
  shared: boolean
  releasing: boolean
  onClose: () => void
  onRelease: () => Promise<void>
}

export function ReleaseReservationDialog({
  reservation,
  baseDomain,
  shared,
  releasing,
  onClose,
  onRelease,
}: ReleaseReservationDialogProps) {
  const fullDomain = reservation
    ? `${reservation.subdomain}.${baseDomain}`
    : "This subdomain"
  const idle = reservation?.claim_status === "idle"
  let description = idle
    ? `${fullDomain} will become available to other users.`
    : `${fullDomain} will stay unavailable until its current tunnel stops, then other users can claim it.`
  if (shared) {
    description = idle
      ? "Any other team can then reserve it, and links that use it will stop being yours."
      : "Any other team can then reserve it. The live tunnel keeps the name until it stops."
  }

  return (
    <AlertDialog
      open={Boolean(reservation)}
      onOpenChange={(open) => !open && !releasing && onClose()}
    >
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Release {fullDomain}?</AlertDialogTitle>
          <AlertDialogDescription>
            {description}
          </AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel disabled={releasing}>Keep reserved</AlertDialogCancel>
          <AlertDialogAction
            disabled={releasing}
            className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
            onClick={(event) => {
              event.preventDefault()
              void onRelease()
            }}
          >
            {releasing && <LoaderCircle className="animate-spin" />}
            Release
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
