import type { ReactNode } from "react"
import { cn } from "@/lib/utils"

/**
 * A small set of mutually exclusive choices shown inline — filters, install
 * methods, the theme switch. One implementation so the padding and selected
 * treatment cannot drift between them.
 */
export interface SegmentedOption<T extends string> {
  value: T
  /** Visible content. Omit when the option is icon-only, and set `label`. */
  content?: ReactNode
  /** Accessible name. Required when `content` is an icon. */
  label?: string
}

interface SegmentedControlProps<T extends string> {
  /** Names the group for screen readers. */
  ariaLabel: string
  options: SegmentedOption<T>[]
  value: T
  onChange: (value: T) => void
  /** `icon` renders square buttons for glyph-only options. */
  variant?: "text" | "icon"
  className?: string
}

export default function SegmentedControl<T extends string>({
  ariaLabel,
  options,
  value,
  onChange,
  variant = "text",
  className,
}: SegmentedControlProps<T>) {
  return (
    <div
      role="radiogroup"
      aria-label={ariaLabel}
      className={cn(
        "inline-flex w-fit shrink-0 rounded-md border p-0.5",
        className,
      )}
    >
      {options.map((option) => {
        const selected = option.value === value
        return (
          <button
            key={option.value}
            type="button"
            role="radio"
            aria-checked={selected}
            aria-label={option.label}
            title={option.label}
            onClick={() => onChange(option.value)}
            className={cn(
              "flex h-7 items-center justify-center rounded-sm text-sm whitespace-nowrap transition-colors pointer-coarse:h-9",
              variant === "icon" ? "w-7 pointer-coarse:w-9" : "px-2.5",
              selected
                ? "bg-muted font-medium text-foreground"
                : "text-muted-foreground hover:text-foreground",
            )}
          >
            {option.content ?? option.label}
          </button>
        )
      })}
    </div>
  )
}
