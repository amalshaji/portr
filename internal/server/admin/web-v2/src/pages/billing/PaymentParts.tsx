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
import { longDate, rupees, type Plan } from "./api"
import type { PlanPayment, Started } from "./use-plan-payment"

/** Only for a team that has not paid before. */
export const RefundNote = () => (
  <>
    <span className="text-foreground">7-day refund on both plans.</span> Ask
    within 7 days and you get your first payment back in full.{" "}
  </>
)

/** Between the payment window and Razorpay's message to the server. */
export function Confirming({ late }: { late: boolean }) {
  return (
    <p role="status" className="rounded-xl border p-5 font-medium">
      {late
        ? "Approved, but Razorpay has not confirmed it yet. Refresh this page in a few minutes. You don’t need to pay again."
        : "Approved. Waiting for Razorpay to confirm it."}
    </p>
  )
}

/** Asks before a payment that starts on a later day. */
export function AgreeDialog({
  payment: { agree, confirmAgreed, dismissAgreed },
  current,
}: {
  payment: PlanPayment
  /** The plan the team has now. */
  current?: Plan
}) {
  return (
    <Confirm
      open={!!agree}
      onClose={dismissAgreed}
      title={agree ? agreeTitle(agree.plan, current) : ""}
      body={agree ? agreeBody(agree.plan, agree.started, current) : ""}
      dismiss="Not now"
      action="Continue"
      onConfirm={confirmAgreed}
    />
  )
}

const agreeTitle = (chosen: Plan, current?: Plan) =>
  !current || chosen.id === current.id
    ? `Keep ${chosen.name}?`
    : `${chosen.id === "team" ? "Upgrade" : "Move"} to ${chosen.name}?`

function agreeBody(chosen: Plan, started: Started, current?: Plan) {
  const day = longDate(started.starts_at!)
  const price = rupees(chosen.amount)
  const check =
    "To check your payment method, Razorpay may take a few rupees now and give them back."
  if (current && chosen.id === "team" && current.id !== "team") {
    return `Team starts as soon as you approve it. What is left of your ${current.name} payment covers the days until ${day}. Then ${price} is charged every month. ${check}`
  }
  const change =
    current && chosen.id !== current.id
      ? `${chosen.name} starts on ${day}. Until then you keep ${current.name}.`
      : "You approve a new payment."
  return `${change} The first ${price} is charged on ${day}, and then every month. ${check}`
}

export function Confirm({
  open,
  onClose,
  title,
  body,
  dismiss,
  action,
  onConfirm,
}: {
  open: boolean
  onClose: () => void
  title: string
  body: string
  dismiss: string
  action: string
  onConfirm: () => void
}) {
  return (
    <AlertDialog open={open} onOpenChange={(next) => !next && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>{title}</AlertDialogTitle>
          <AlertDialogDescription>{body}</AlertDialogDescription>
        </AlertDialogHeader>
        <AlertDialogFooter>
          <AlertDialogCancel>{dismiss}</AlertDialogCancel>
          <AlertDialogAction onClick={onConfirm}>{action}</AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  )
}
