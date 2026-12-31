import type { ReactNode } from "react"
import { cn } from "@/lib/utils"

/** Something about the whole team, shown above the content of every page. */
export default function Notice({
  icon,
  title,
  children,
  action,
  urgent = false,
}: {
  icon: ReactNode
  title: string
  children?: ReactNode
  /** A button or link that deals with it. */
  action?: ReactNode
  /** Whether something is wrong. */
  urgent?: boolean
}) {
  return (
    <div
      role="status"
      className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 rounded-xl border bg-card px-5 py-4 text-sm"
    >
      <div className="flex min-w-0 flex-1 basis-64 items-start gap-3">
        <span
          className={cn(
            "mt-0.5 shrink-0 text-muted-foreground [&_svg]:size-4",
            urgent && "text-destructive",
          )}
        >
          {icon}
        </span>
        <div className="min-w-0">
          <p className="font-medium">{title}</p>
          {children && (
            <p className="mt-0.5 max-w-[65ch] text-muted-foreground">
              {children}
            </p>
          )}
        </div>
      </div>
      {action}
    </div>
  )
}
