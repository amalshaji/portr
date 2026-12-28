import { Copy } from "lucide-react"
import { Button } from "@/components/ui/button"
import { copyCodeToClipboard } from "@/lib/utils"

/** A shell command with a button that copies it. */
export default function Command({
  command,
  copyLabel,
}: {
  command: string
  copyLabel: string
}) {
  return (
    <div className="flex items-center gap-2 rounded-md border bg-subtle py-1 pr-1 pl-3">
      <code className="min-w-0 flex-1 py-1.5 text-[13px] [overflow-wrap:anywhere]">
        {command}
      </code>
      <Button
        type="button"
        variant="ghost"
        size="icon"
        aria-label={copyLabel}
        className="text-muted-foreground"
        onClick={() => copyCodeToClipboard(command)}
      >
        <Copy />
      </Button>
    </div>
  )
}
