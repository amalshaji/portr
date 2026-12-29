import type { ReactNode } from "react"
import Panel from "@/components/Panel"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import type { useUsage } from "@/hooks/use-usage"
import type { UsageReport } from "@/lib/usage"

/** A panel that shows part of a report, once there is one. */
export default function UsagePanel({
  title,
  action,
  usage: { report, error, retry },
  children,
}: {
  title: string
  action?: ReactNode
  usage: ReturnType<typeof useUsage>
  children: (report: UsageReport) => ReactNode
}) {
  return (
    <Panel title={title} action={action} flush>
      {report ? (
        children(report)
      ) : error ? (
        <div className="flex h-60 flex-col items-center justify-center gap-3 px-5 text-center">
          <p className="text-sm text-muted-foreground">{error}</p>
          <Button variant="outline" onClick={retry}>
            Try again
          </Button>
        </div>
      ) : (
        <div className="p-5">
          <Skeleton className="h-50 w-full rounded-sm" />
        </div>
      )}
    </Panel>
  )
}
