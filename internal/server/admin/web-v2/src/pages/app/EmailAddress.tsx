import { useState, type FormEvent } from "react"
import { LoaderCircle, Mail } from "lucide-react"
import { toast } from "sonner"
import CodeForm, { ResendCode } from "@/components/CodeForm"
import Panel from "@/components/Panel"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { errorText, request } from "@/lib/request"

/** Changes the address on a hosted account, once a code shows it is theirs. */
export default function EmailAddress({
  email,
  onChanged,
}: {
  email: string
  onChanged: () => Promise<void>
}) {
  const [step, setStep] = useState<"shown" | "address" | "code">("shown")
  const [address, setAddress] = useState("")
  const [error, setError] = useState("")
  const [busy, setBusy] = useState(false)

  const close = () => {
    setStep("shown")
    setAddress("")
    setError("")
  }

  const sendCode = () =>
    request<void>("/user/me/email", {
      method: "POST",
      body: { email: address.trim() },
    })

  const submitAddress = async (event: FormEvent) => {
    event.preventDefault()
    if (!address.trim()) {
      setError("Enter your new email address.")
      return
    }
    setBusy(true)
    setError("")
    try {
      await sendCode()
      setStep("code")
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  const verify = async (code: string) => {
    await request("/user/me/email/verify", { method: "POST", body: { code } })
    toast.success("Email address changed")
    close()
    await onChanged()
  }

  return (
    <Panel
      icon={<Mail />}
      title="Email address"
      description="Invites and notices go here. Changing it doesn’t change how you sign in."
    >
      {step === "shown" && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="min-w-0 truncate">{email}</p>
          <Button variant="outline" onClick={() => setStep("address")}>
            Change email
          </Button>
        </div>
      )}
      {step === "address" && (
        <form noValidate className="space-y-2" onSubmit={submitAddress}>
          <Label htmlFor="new_email">New email address</Label>
          <div className="flex flex-wrap gap-2">
            <Input
              id="new_email"
              type="email"
              autoComplete="email"
              autoFocus
              className="flex-1 basis-60"
              value={address}
              aria-invalid={error ? true : undefined}
              aria-describedby={error ? "new-email-error" : undefined}
              onChange={(event) => {
                setAddress(event.target.value)
                setError("")
              }}
            />
            <Button type="submit" disabled={busy}>
              {busy && <LoaderCircle className="animate-spin" />}
              Send code
            </Button>
            <Button type="button" variant="outline" onClick={close}>
              Cancel
            </Button>
          </div>
          {error && (
            <p
              id="new-email-error"
              role="alert"
              className="text-sm text-destructive"
            >
              {error}
            </p>
          )}
        </form>
      )}
      {step === "code" && (
        <div className="max-w-[368px] space-y-3">
          <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
            Enter the 6-digit code we sent to{" "}
            <span className="text-foreground">{address.trim()}</span>.
          </p>
          <CodeForm action="Change email" onSubmit={verify} />
          <div className="flex flex-wrap items-center gap-x-6">
            <ResendCode onResend={sendCode} />
            <Button variant="link" size="lg" className="px-0" onClick={close}>
              Cancel
            </Button>
          </div>
        </div>
      )}
    </Panel>
  )
}
