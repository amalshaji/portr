import { useState, type FormEvent } from "react"
import { LoaderCircle } from "lucide-react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { errorText } from "@/lib/request"

/** Asks for the 6 digits from an email. onSubmit throws when they are refused. */
export default function CodeForm({
  action,
  onSubmit,
}: {
  action: string
  onSubmit: (code: string) => Promise<void>
}) {
  const [code, setCode] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (code.length !== 6) {
      setError("Enter all 6 digits.")
      return
    }
    setBusy(true)
    setError("")
    try {
      await onSubmit(code)
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return (
    <form noValidate className="space-y-3" onSubmit={submit}>
      <Label htmlFor="code">Code</Label>
      <Input
        id="code"
        inputMode="numeric"
        autoComplete="one-time-code"
        className="h-14 text-center font-mono text-2xl! tracking-[0.4em] pointer-coarse:h-14"
        value={code}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? "code-error" : undefined}
        onChange={(event) => {
          setCode(event.target.value.replace(/\D/g, "").slice(0, 6))
          setError("")
        }}
      />
      {error && (
        <p id="code-error" role="alert" className="text-sm text-destructive">
          {error}
        </p>
      )}
      <Button type="submit" size="lg" className="w-full" disabled={busy}>
        {busy && <LoaderCircle className="animate-spin" />}
        {action}
      </Button>
    </form>
  )
}

/** Sends the code again, at most once until the page is opened anew. */
export function ResendCode({ onResend }: { onResend: () => Promise<void> }) {
  const [state, setState] = useState<"ready" | "sending" | "sent">("ready")
  const [error, setError] = useState("")

  const resend = async () => {
    setState("sending")
    setError("")
    try {
      await onResend()
      setState("sent")
    } catch (err) {
      setError(errorText(err))
      setState("ready")
    }
  }

  return (
    <>
      <Button
        type="button"
        variant="link"
        size="lg"
        className="px-0"
        disabled={state !== "ready"}
        onClick={() => void resend()}
      >
        {state === "sent" ? "New code sent" : "Send a new code"}
      </Button>
      {error && (
        <p role="alert" className="order-last w-full text-sm text-destructive">
          {error}
        </p>
      )}
    </>
  )
}
