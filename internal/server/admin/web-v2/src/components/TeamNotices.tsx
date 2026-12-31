import { CircleAlert } from "lucide-react"
import HandoverNotice from "@/components/HandoverNotice"
import PlanNotice from "@/components/PlanNotice"
import Notice from "@/components/Notice"
import { useUserStore } from "@/lib/store"

/** Starts a sentence. The server has the same words for the command line. */
function ContactSupport() {
  const email = useUserStore((state) => state.authConfig?.support_email)
  if (!email) return "Contact support"
  return (
    <>
      Write to{" "}
      <a
        href={`mailto:${email}`}
        className="text-foreground underline underline-offset-4 [overflow-wrap:anywhere]"
      >
        {email}
      </a>
    </>
  )
}

/** What everyone in the team should know, on every page. */
export default function TeamNotices() {
  const team = useUserStore((state) => state.currentUser?.team)

  return (
    <>
      {team?.suspended && (
        <Notice urgent icon={<CircleAlert />} title="This team is suspended">
          Its tunnels are closed, and new ones cannot open. Nothing was deleted.{" "}
          <ContactSupport /> to find out why.
        </Notice>
      )}
      {!team?.suspended && <PlanNotice />}
      <HandoverNotice />
    </>
  )
}
