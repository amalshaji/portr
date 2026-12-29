import { Link, useParams } from "react-router-dom"
import { Button } from "@/components/ui/button"

/** Takes the place of a page that the Solo plan does not include. */
export default function NeedsTeamPlan({
  title,
  children,
}: {
  title: string
  children: string
}) {
  const { team } = useParams<{ team: string }>()

  return (
    <section className="rounded-xl border px-6 py-12 sm:px-10">
      <h2 className="text-2xl font-semibold tracking-[-0.03em]">{title}</h2>
      <p className="mt-2 max-w-[56ch] text-muted-foreground">{children}</p>
      <Button className="mt-6" asChild>
        <Link to={`/${team}/billing`}>Upgrade to Team</Link>
      </Button>
    </section>
  )
}
