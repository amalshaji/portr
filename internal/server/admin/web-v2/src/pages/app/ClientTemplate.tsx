import { useCallback, useEffect, useState } from "react"
import { useParams } from "react-router-dom"
import { FileCode, LoaderCircle } from "lucide-react"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import NeedsTeamPlan from "@/components/NeedsTeamPlan"
import Panel from "@/components/Panel"
import YamlEditor from "@/components/YamlEditor"
import { useTeamPlan } from "@/hooks/use-team-plan"
import { useUserStore } from "@/lib/store"
import type { ClientTemplate as ClientTemplateType } from "@/types"

const templatePlaceholder = `tunnels:
  - name: web
    subdomain: acme-web
    port: 3000
  - name: api
    subdomain: acme-api
    port: 8000
groups:
  frontend: [web, api]`

export default function ClientTemplate() {
  const { team } = useParams<{ team: string }>()
  const { currentUser } = useUserStore()
  const plan = useTeamPlan(team)?.plan
  const canEdit = currentUser?.role !== "member"

  const [template, setTemplate] = useState("")
  const [savedTemplate, setSavedTemplate] = useState("")
  const [loading, setLoading] = useState(true)
  const [loadError, setLoadError] = useState(false)
  const [saving, setSaving] = useState(false)
  const [validationError, setValidationError] = useState("")

  const loadTemplate = useCallback(async () => {
    if (!team) return

    setLoading(true)
    setLoadError(false)
    try {
      const response = await fetch("/api/v1/config/template", {
        headers: { "x-team-slug": team },
      })
      if (!response.ok) {
        throw new Error("Failed to load client template")
      }

      const data: ClientTemplateType = await response.json()
      setTemplate(data.template)
      setSavedTemplate(data.template)
    } catch (error) {
      console.error("Error fetching client template:", error)
      setLoadError(true)
      toast.error("Failed to load the client template")
    } finally {
      setLoading(false)
    }
  }, [team])

  useEffect(() => {
    loadTemplate()
  }, [loadTemplate])

  const handleSave = async () => {
    if (!team) return

    setSaving(true)
    setValidationError("")
    try {
      const response = await fetch("/api/v1/config/template", {
        method: "PUT",
        headers: {
          "Content-Type": "application/json",
          "x-team-slug": team,
        },
        body: JSON.stringify({ template }),
      })

      if (!response.ok) {
        const { error } = await response.json()
        setValidationError(error || "Failed to save the client template")
        return
      }

      const data: ClientTemplateType = await response.json()
      setTemplate(data.template)
      setSavedTemplate(data.template)
      toast.success("Client template saved")
    } catch (error) {
      console.error("Error saving client template:", error)
      toast.error("Failed to save the client template")
    } finally {
      setSaving(false)
    }
  }

  if (plan?.id === "solo") {
    return (
      <NeedsTeamPlan title="Share one setup with your team">
        Client templates give everyone the same tunnels and groups. They come
        with the Team plan, along with invites and roles.
      </NeedsTeamPlan>
    )
  }

  if (loading) {
    return (
      <div className="space-y-6" role="status" aria-label="Loading client template">
        <Skeleton className="h-5 w-72 max-w-full" />
        <Skeleton className="h-96 w-full rounded-xl" />
      </div>
    )
  }

  if (loadError) {
    return (
      <div className="py-12 text-center">
        <p className="font-medium">The client template could not be loaded.</p>
        <p className="mt-1 text-sm text-muted-foreground">
          Your saved template has not been changed.
        </p>
        <Button
          type="button"
          variant="outline"
          className="mt-5"
          onClick={loadTemplate}
        >
          Retry
        </Button>
      </div>
    )
  }

  return (
    <div className="space-y-6">
      <p className="text-muted-foreground">
        Share one set of tunnels and groups with everyone on the team.
      </p>

      <Panel
        icon={<FileCode />}
        title="Tunnels and groups"
        description="Members get this template when they run portr auth set, and can refresh it any time with portr config pull. Only tunnels and groups can be set here. Leave it empty to remove the team template."
      >
        <YamlEditor
          id="client-template"
          aria-label="Client template"
          aria-invalid={validationError ? true : undefined}
          aria-describedby={validationError ? "client-template-error" : undefined}
          rows={14}
          readOnly={!canEdit}
          placeholder={templatePlaceholder}
          value={template}
          onChange={(e) => {
            setTemplate(e.target.value)
            setValidationError("")
          }}
        />

        {validationError && (
          <p
            id="client-template-error"
            className="text-sm text-destructive"
            role="alert"
          >
            {validationError}
          </p>
        )}

        {canEdit ? (
          <div className="flex justify-end">
            <Button
              onClick={handleSave}
              disabled={saving || template === savedTemplate}
            >
              {saving && <LoaderCircle className="animate-spin" />}
              Save template
            </Button>
          </div>
        ) : (
          <p className="text-sm text-muted-foreground">
            Only team admins can change the client template.
          </p>
        )}
      </Panel>
    </div>
  )
}
