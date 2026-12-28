import type { ReactNode } from "react"

/** A row of headline numbers that share one frame. */
export default function Stats({
  items,
}: {
  items: { label: string; value: ReactNode }[]
}) {
  return (
    <dl className="grid divide-y overflow-hidden rounded-xl border bg-card sm:grid-cols-3 sm:divide-x sm:divide-y-0">
      {items.map(({ label, value }) => (
        <div
          key={label}
          className="px-5 py-4 max-sm:flex max-sm:items-center max-sm:justify-between"
        >
          <dt className="text-sm text-muted-foreground">{label}</dt>
          <dd className="text-3xl font-semibold tracking-[-0.03em] tabular-nums max-sm:text-xl sm:mt-1">
            {value}
          </dd>
        </div>
      ))}
    </dl>
  )
}
