import { useMemo, useRef, type ReactNode } from "react"
import { cn } from "@/lib/utils"

// Comments, quoted strings, keys, bare values and punctuation, in the order of
// the classes below. Only for colour: the server decides what is valid.
const token =
  /((?<=^|\s)#.*$)|("[^"\n]*"|'[^'\n]*')|([\w.-]+)(?=\s*:(?:\s|$))|(?<![\w.-])(\d+|true|false|null)(?![\w.-])|([[\]{}:,]|(?<=^\s*)-(?=\s))/gm
const tokenClasses = [
  "text-muted-foreground italic",
  "text-code-string",
  "text-code-key",
  "text-code-number",
  "text-muted-foreground",
]

function highlight(source: string): ReactNode[] {
  const parts: ReactNode[] = []
  let end = 0
  for (const match of source.matchAll(token)) {
    const kind = match.slice(1).findIndex((group) => group !== undefined)
    parts.push(
      source.slice(end, match.index),
      <span key={match.index} className={tokenClasses[kind]}>
        {match[0]}
      </span>,
    )
    end = match.index + match[0].length
  }
  parts.push(source.slice(end))
  return parts
}

/**
 * A plain textarea with a coloured copy of its text drawn exactly behind it, so
 * typing, undo, selection and screen readers all work as usual.
 */
export default function YamlEditor({
  value,
  className,
  ...props
}: React.ComponentProps<"textarea"> & { value: string }) {
  const copy = useRef<HTMLPreElement>(null)
  const colored = useMemo(() => highlight(value), [value])
  // Both layers need the same metrics. 16px on phones stops iOS zooming in.
  const text =
    "px-3 py-2.5 font-mono text-[13px] leading-6 whitespace-pre [tab-size:2] max-sm:text-base"

  return (
    <div
      className={cn(
        "relative overflow-hidden rounded-md border border-input focus-within:border-ring focus-within:ring-3 focus-within:ring-ring/50 has-aria-invalid:border-destructive",
        className,
      )}
    >
      <pre
        ref={copy}
        aria-hidden="true"
        className={cn(text, "pointer-events-none absolute top-0 left-0")}
      >
        {colored}
      </pre>
      <textarea
        {...props}
        value={value}
        spellCheck={false}
        autoCapitalize="off"
        autoCorrect="off"
        wrap="off"
        onScroll={({ currentTarget }) => {
          if (!copy.current) return
          copy.current.style.transform = `translate(${-currentTarget.scrollLeft}px, ${-currentTarget.scrollTop}px)`
        }}
        className={cn(
          text,
          "relative block w-full resize-none overflow-auto bg-transparent text-transparent caret-foreground outline-none selection:bg-live/30 selection:text-transparent placeholder:text-muted-foreground/70",
        )}
      />
    </div>
  )
}
