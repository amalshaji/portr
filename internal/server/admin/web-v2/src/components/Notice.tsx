import type { ReactNode } from "react"

/** Something about the whole team, shown above the content of every page. */
export default function Notice({
  icon,
  title,
  children,
  action,
}: {
  icon: ReactNode
  title: string
  children?: ReactNode
  /** A button or link that deals with it. */
  action?: ReactNode
}) {
  return (
    <div
      role="status"
      className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3 rounded-xl border bg-card px-5 py-4 text-sm"
    >
      <div className="flex min-w-0 flex-1 basis-64 items-start gap-3">
        <span className="mt-0.5 shrink-0 text-destructive [&_svg]:size-4">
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
