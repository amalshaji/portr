import { useState, type FormEvent } from "react"
import { LoaderCircle } from "lucide-react"
import SignedOutPage from "@/components/SignedOutPage"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Textarea } from "@/components/ui/textarea"
import { useAuthConfig } from "@/lib/auth-config"
import { errorText, request, RequestError } from "@/lib/request"
import NotFound from "@/pages/NotFound"

type Field = "address" | "details" | "email" | "form"

const fieldOf: Record<string, Field> = {
  invalid_address: "address",
  invalid_details: "details",
  invalid_email: "email",
}

/** Where anyone can report a tunnel, signed in or not. */
export default function ReportAbuse() {
  const { config, failed } = useAuthConfig()
  const [report, setReport] = useState({ address: "", details: "", email: "" })
  const [error, setError] = useState<{ field: Field; text: string } | null>(
    null,
  )
  const [sending, setSending] = useState(false)
  const [sent, setSent] = useState(false)

  // Someone with something to report can also try while the settings are missing.
  if (!config && !failed) return null
  if (config && !config.hosted) return <NotFound />

  if (sent) {
    return (
      <SignedOutPage
        title="Report sent"
        description="Thank you. We will look at it, and won’t tell the team who reported it."
      >
        <Button
          size="lg"
          variant="outline"
          className="mt-8"
          onClick={() => {
            setReport({ address: "", details: "", email: report.email })
            setSent(false)
          }}
        >
          Report another address
        </Button>
      </SignedOutPage>
    )
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setError(null)
    if (!report.address.trim()) {
      return setError({ field: "address", text: "Enter the address." })
    }
    if (!report.details.trim()) {
      return setError({ field: "details", text: "Describe the problem." })
    }
    setSending(true)
    try {
      await request("/abuse-reports", { method: "POST", body: report })
      setSent(true)
    } catch (err) {
      const code = err instanceof RequestError ? err.code : ""
      setError({ field: fieldOf[code] ?? "form", text: errorText(err) })
    } finally {
      setSending(false)
    }
  }

  const control = (field: "address" | "details" | "email") => ({
    id: `report-${field}`,
    value: report[field],
    "aria-invalid": error?.field === field ? true : undefined,
    "aria-describedby":
      error?.field === field ? `report-${field}-error` : undefined,
    onChange: (
      event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement>,
    ) => {
      setReport({ ...report, [field]: event.target.value })
      if (error?.field === field) setError(null)
    },
  })
  const errorFor = (field: Field) =>
    error?.field === field && (
      <p
        id={`report-${field}-error`}
        role="alert"
        className="text-sm text-destructive"
      >
        {error.text}
      </p>
    )

  return (
    <SignedOutPage
      title="Report abuse"
      description="Tell us about a Portr address that is used for phishing, malware or anything else harmful."
    >
      <form onSubmit={submit} noValidate className="mt-8 space-y-6">
        <div className="space-y-2">
          <Label htmlFor="report-address">Address</Label>
          <Input
            {...control("address")}
            inputMode="url"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
            maxLength={500}
            placeholder="https://name.portr.space"
          />
          {errorFor("address")}
        </div>
        <div className="space-y-2">
          <Label htmlFor="report-details">What is wrong?</Label>
          <Textarea
            {...control("details")}
            rows={5}
            maxLength={5000}
            placeholder="What the page does, and how you got there"
          />
          {errorFor("details")}
        </div>
        <div className="space-y-2">
          <Label htmlFor="report-email">
            Your email
            <span className="font-normal text-muted-foreground">Optional</span>
          </Label>
          <Input
            {...control("email")}
            type="email"
            autoComplete="email"
            maxLength={255}
            placeholder="you@example.com"
          />
          {errorFor("email") || (
            <p className="text-sm text-muted-foreground">
              Only for questions about this report.
            </p>
          )}
        </div>
        {errorFor("form")}
        <Button type="submit" size="lg" className="w-full" disabled={sending}>
          {sending && <LoaderCircle className="animate-spin" />}
          Send report
        </Button>
      </form>
    </SignedOutPage>
  )
}
