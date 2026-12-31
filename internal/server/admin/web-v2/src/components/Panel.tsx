import type { ReactNode } from "react"
import { cn } from "@/lib/utils"

/**
 * The console's one surface: a bordered card, optionally with a titled header
 * and a trailing action. Every page is built from these, so the border, radius
 * and header rhythm are defined once here rather than re-typed per page.
 */
interface PanelProps {
  title?: ReactNode
  description?: ReactNode
  /** Rendered at the trailing edge of the header. */
  action?: ReactNode
  /** Shown before the title — used for the settings pages' section icons. */
  icon?: ReactNode
  /** Drop the body padding when the content manages its own (tables, lists). */
  flush?: boolean
  /** Marks something that cannot be undone. */
  danger?: boolean
  className?: string
  children: ReactNode
}

export default function Panel({
  title,
  description,
  action,
  icon,
  flush = false,
  danger = false,
  className,
  children,
}: PanelProps) {
  return (
    <section
      className={cn(
        "overflow-hidden rounded-xl border bg-card",
        danger && "border-destructive/40",
        className,
      )}
    >
      {title && (
        <header className="flex flex-wrap items-start justify-between gap-3 border-b px-5 py-4">
          <div className="flex min-w-0 items-start gap-3">
            {icon && (
              <span className="mt-1 shrink-0 text-muted-foreground [&_svg]:size-4">
                {icon}
              </span>
            )}
            <div className="min-w-0">
              <h2 className="font-semibold tracking-tight">{title}</h2>
              {description && (
                <p className="mt-0.5 max-w-[65ch] text-sm text-muted-foreground">
                  {description}
                </p>
              )}
            </div>
          </div>
          {action}
        </header>
      )}
      <div className={cn(!flush && "space-y-4 p-5")}>{children}</div>
    </section>
  )
}
