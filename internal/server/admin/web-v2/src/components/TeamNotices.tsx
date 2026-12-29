import { CircleAlert } from "lucide-react"
import HandoverNotice from "@/components/HandoverNotice"
import PlanNotice from "@/components/PlanNotice"
import Notice from "@/components/Notice"
import { useUserStore } from "@/lib/store"

/** What everyone in the team should know, on every page. */
export default function TeamNotices() {
  const team = useUserStore((state) => state.currentUser?.team)

  return (
    <>
      {team?.suspended && (
        <Notice urgent icon={<CircleAlert />} title="This team is suspended">
          Its tunnels are closed, and new ones cannot open. Nothing was deleted.
          Contact support to find out why.
        </Notice>
      )}
      {!team?.suspended && <PlanNotice />}
      <HandoverNotice />
    </>
  )
}
