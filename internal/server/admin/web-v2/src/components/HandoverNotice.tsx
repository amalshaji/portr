import { useEffect, useState } from "react"
import { useParams } from "react-router-dom"
import { LoaderCircle, UserRoundCheck } from "lucide-react"
import { toast } from "sonner"
import Notice from "@/components/Notice"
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
import { useHandover } from "@/hooks/use-handover"
import { openPage } from "@/lib/next"
import { openCheckout, type CheckoutSubscription } from "@/lib/razorpay"
import { errorText, request } from "@/lib/request"
import { useUserStore } from "@/lib/store"
import type { CurrentTeamUser } from "@/types"

// Razorpay tells the server about a payment by itself, usually in seconds.
const CONFIRM_TRIES = 15
const CONFIRM_EVERY_MS = 2000

/** A payment to approve. With starts_at the first charge is on a later day. */
interface Payment extends CheckoutSubscription {
  accepted: false
  starts_at: string | null
}

const longDate = (value: string) =>
  new Date(value).toLocaleDateString("en-GB", {
    day: "numeric",
    month: "long",
    year: "numeric",
  })

/** Asks a member, on every page, whether they want to own the team. */
export default function HandoverNotice() {
  const { team = "" } = useParams<{ team: string }>()
  const currentUser = useUserStore((state) => state.currentUser)
  const { handover, load } = useHandover(team)
  const [asking, setAsking] = useState(false)
  const [payment, setPayment] = useState<Payment | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState("")
  const [confirming, setConfirming] = useState<"no" | "yes" | "late">("no")

  useEffect(() => {
    if (confirming !== "yes") return
    let tries = 0
    let current = true
    const timer = setInterval(() => {
      tries += 1
      if (tries > CONFIRM_TRIES) {
        setConfirming("late")
        return
      }
      request<CurrentTeamUser>("/user/me", { team })
        .then((me) => {
          if (current && me.role === "owner") openPage(`/${team}/users`)
        })
        // The next try asks again.
        .catch(() => {})
    }, CONFIRM_EVERY_MS)
    return () => {
      current = false
      clearInterval(timer)
    }
  }, [confirming, team])

  if (confirming !== "no") {
    return (
      <Notice icon={<UserRoundCheck />} title="Payments approved">
        {confirming === "late"
          ? "Razorpay has not confirmed it yet. Refresh this page in a few minutes. You don’t need to pay again."
          : "You become the owner as soon as Razorpay confirms it."}
      </Notice>
    )
  }
  if (!handover?.for_me) return null

  const teamName = currentUser?.team?.name ?? team

  const run = async (action: () => Promise<void>) => {
    setBusy(true)
    setError("")
    try {
      await action()
    } catch (err) {
      setError(errorText(err))
      // It may have been taken back in the meantime.
      void load()
    } finally {
      setBusy(false)
    }
  }

  const accept = () =>
    run(async () => {
      const answer = await request<{ accepted: true } | Payment>(
        "/team/handover/accept",
        { method: "POST", team },
      )
      if (answer.accepted) openPage(`/${team}/users`)
      else setPayment(answer)
    })

  const refuse = () =>
    run(async () => {
      await request("/team/handover", { method: "DELETE", team })
      toast.success("Request refused")
      await load()
    })

  const pay = (started: Payment) =>
    run(async () => {
      const paid = await openCheckout(
        started,
        { description: "Team plan", email: currentUser?.user.email },
        (message) => toast.error(message),
      )
      if (paid) setConfirming("yes")
      else toast.info("Payment cancelled")
    })

  return (
    <>
      <Notice
        icon={<UserRoundCheck />}
        title={`You are asked to become the owner of ${teamName}`}
        action={
          <div className="flex gap-2">
            <Button
              variant="outline"
              disabled={busy}
              onClick={() => void refuse()}
            >
              Refuse
            </Button>
            <Button disabled={busy} onClick={() => setAsking(true)}>
              {busy && <LoaderCircle className="animate-spin" />}
              Accept
            </Button>
          </div>
        }
      >
        {error ||
          `The owner handles payments and can delete the team. You can answer until ${longDate(handover.expires_at)}.`}
      </Notice>

      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle className="[overflow-wrap:anywhere]">
              Become the owner of {teamName}?
            </AlertDialogTitle>
            <AlertDialogDescription>
              {handover.needs_payment
                ? "The team pays for its plan, so you approve your own payments next. Once that is confirmed, you are the owner and the owner of today becomes an admin."
                : "The owner of today becomes an admin. You handle payments from then on."}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Not now</AlertDialogCancel>
            <AlertDialogAction onClick={() => void accept()}>
              {handover.needs_payment ? "Continue" : "Become the owner"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog
        open={payment !== null}
        onOpenChange={(open) => !open && setPayment(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Approve your payments</AlertDialogTitle>
            <AlertDialogDescription>
              {payment?.starts_at
                ? `The current owner has paid until ${longDate(payment.starts_at)}. The Team plan is first charged to you on that day, and then every month. To check your payment method, Razorpay may take a few rupees now and give them back.`
                : "The Team plan is charged to you now, and then every month."}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Not now</AlertDialogCancel>
            <AlertDialogAction
              onClick={() => payment && void pay(payment)}
            >
              Continue to payment
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </>
  )
}
