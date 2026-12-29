import type { ComponentProps } from "react"

/** A field with the fixed part of an address in front of or behind it. */
export default function AffixInput({
  prefix,
  suffix,
  ...props
}: Omit<ComponentProps<"input">, "prefix"> & {
  prefix?: string
  suffix?: string
}) {
  return (
    <div className="flex h-8 overflow-hidden rounded-md border border-input transition-shadow focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50 has-[[aria-invalid=true]]:border-destructive pointer-coarse:h-10">
      {prefix && (
        <span className="flex max-w-[60%] items-center border-r bg-subtle px-3 text-sm text-muted-foreground">
          <span className="truncate">{prefix}</span>
        </span>
      )}
      <input
        autoComplete="off"
        spellCheck={false}
        className="w-full min-w-0 flex-1 bg-transparent px-3 text-sm outline-none max-sm:text-base placeholder:text-muted-foreground"
        {...props}
      />
      {suffix && (
        <span className="flex max-w-[60%] items-center border-l bg-subtle px-3 text-sm text-muted-foreground">
          <span className="truncate">{suffix}</span>
        </span>
      )}
    </div>
  )
}
