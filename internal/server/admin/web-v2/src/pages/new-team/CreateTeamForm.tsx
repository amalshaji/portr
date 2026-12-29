import { useState, type FormEvent } from "react"
import { LoaderCircle } from "lucide-react"
import AffixInput from "@/components/AffixInput"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { errorText, request, RequestError } from "@/lib/request"
import { slugFromName } from "@/lib/team-slug"

/** The address follows the name until the person types their own. */
export default function CreateTeamForm({
  onCreated,
}: {
  onCreated: (slug: string) => void
}) {
  const [name, setName] = useState("")
  const [chosenSlug, setChosenSlug] = useState<string | null>(null)
  const [nameError, setNameError] = useState("")
  const [slugError, setSlugError] = useState("")
  const [busy, setBusy] = useState(false)
  const slug = chosenSlug ?? slugFromName(name).slice(0, 48)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setNameError("")
    setSlugError("")
    if (!name.trim()) return setNameError("Give your team a name.")
    if (!slug) return setSlugError("Add a URL using letters or numbers.")

    setBusy(true)
    try {
      const team = await request<{ slug: string }>("/team/", {
        method: "POST",
        body: { name: name.trim(), slug: slugFromName(slug) },
      })
      onCreated(team.slug)
    } catch (err) {
      const aboutSlug =
        err instanceof RequestError && err.code.startsWith("slug_")
      if (aboutSlug) setSlugError(errorText(err))
      else setNameError(errorText(err))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} noValidate className="mt-8 space-y-6">
      <div className="space-y-2">
        <Label htmlFor="team-name">Team name</Label>
        <Input
          id="team-name"
          autoComplete="organization"
          maxLength={64}
          placeholder="Kirana Labs"
          value={name}
          aria-invalid={nameError ? true : undefined}
          aria-describedby={nameError ? "team-name-error" : undefined}
          onChange={(event) => {
            setName(event.target.value)
            setNameError("")
          }}
        />
        {nameError && (
          <p
            id="team-name-error"
            role="alert"
            className="text-sm text-destructive"
          >
            {nameError}
          </p>
        )}
      </div>
      <div className="space-y-2">
        <Label htmlFor="team-slug">Team URL</Label>
        <AffixInput
          id="team-slug"
          prefix={`${window.location.host}/`}
          maxLength={48}
          placeholder="kirana-labs"
          value={slug}
          aria-invalid={slugError ? true : undefined}
          aria-describedby={slugError ? "team-slug-error" : undefined}
          onChange={(event) => {
            setChosenSlug(
              event.target.value.toLowerCase().replace(/[^a-z0-9-]/g, "-"),
            )
            setSlugError("")
          }}
        />
        {slugError && (
          <p
            id="team-slug-error"
            role="alert"
            className="text-sm text-destructive"
          >
            {slugError}
          </p>
        )}
      </div>
      <Button type="submit" size="lg" className="w-full" disabled={busy}>
        {busy && <LoaderCircle className="animate-spin" />}
        Create team
      </Button>
    </form>
  )
}
