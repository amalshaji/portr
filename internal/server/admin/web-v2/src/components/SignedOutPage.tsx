import type { ReactNode } from "react"
import PortrMark from "@/components/PortrMark"
import { cn } from "@/lib/utils"

/** The narrow page for everything outside a team: signing in, invites, new teams. */
export default function SignedOutPage({
  title,
  description,
  className,
  children,
}: {
  title: ReactNode
  description?: ReactNode
  /** Overrides the width, for pages that need more than one column. */
  className?: string
  children?: ReactNode
}) {
  return (
    <div className="flex min-h-dvh flex-col">
      <header className="mx-auto flex h-16 w-full max-w-[1120px] items-center px-4 sm:px-6">
        <a
          href="https://portr.dev"
          target="_blank"
          rel="noopener noreferrer"
          className="flex h-9 items-center gap-2 rounded-md text-[17px] font-semibold tracking-tight pointer-coarse:h-11"
        >
          <PortrMark />
          Portr
        </a>
      </header>
      <main
        className={cn(
          "mx-auto w-full max-w-[400px] flex-1 px-4 pt-[6vh] pb-28",
          className,
        )}
      >
        <h1 className="text-[32px] leading-tight font-semibold tracking-[-0.03em] [overflow-wrap:anywhere]">
          {title}
        </h1>
        {description && (
          <p className="mt-2 text-muted-foreground [overflow-wrap:anywhere]">
            {description}
          </p>
        )}
        {children}
      </main>
    </div>
  )
}
