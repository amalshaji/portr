import { cn } from "@/lib/utils"

/** Decorative: put the state in text beside it too. */
export default function StatusDot({ live }: { live: boolean }) {
  return (
    <span
      aria-hidden="true"
      className={cn(
        "size-2 shrink-0 rounded-full",
        live ? "bg-live" : "border border-muted-foreground/60",
      )}
    />
  )
}
