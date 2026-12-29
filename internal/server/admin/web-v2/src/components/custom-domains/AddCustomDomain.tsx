import { useState, type FormEvent } from "react"
import { Link } from "react-router-dom"
import { LoaderCircle, Plus } from "lucide-react"
import Panel from "@/components/Panel"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { errorText } from "@/lib/request"
import { cn } from "@/lib/utils"
import type { ReservedSubdomain } from "@/types"
import SubdomainSelect from "./SubdomainSelect"

/** What is left of a pasted link. */
const hostOf = (value: string) =>
  value
    .trim()
    .toLowerCase()
    .replace(/^https?:\/\//, "")
    .replace(/\/.*$/, "")

export default function AddCustomDomain({
  team,
  reservations,
  baseDomain,
  onAdd,
}: {
  team: string
  reservations: ReservedSubdomain[]
  baseDomain: string
  onAdd: (domain: string, subdomain: string) => Promise<void>
}) {
  const [domain, setDomain] = useState("")
  const [picked, setPicked] = useState("")
  const [adding, setAdding] = useState(false)
  const [error, setError] = useState("")
  const opens = picked || reservations[0]?.subdomain

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setAdding(true)
    setError("")
    try {
      await onAdd(hostOf(domain), opens)
      setDomain("")
    } catch (err) {
      setError(errorText(err))
    } finally {
      setAdding(false)
    }
  }

  return (
    <Panel title="Add your domain">
      {!opens ? (
        <div>
          <p className="text-sm text-muted-foreground">
            A custom domain opens one of your reserved subdomains, so reserve
            one first.
          </p>
          <Button variant="outline" className="mt-4" asChild>
            <Link to={`/${team}/reserved-domains`}>Reserve a subdomain</Link>
          </Button>
        </div>
      ) : (
        <form onSubmit={submit} noValidate>
          <div className="grid items-end gap-3 md:grid-cols-[minmax(0,1fr)_minmax(0,220px)_auto]">
            <div className="space-y-2">
              <Label htmlFor="custom-domain">Domain</Label>
              <Input
                id="custom-domain"
                placeholder="dev.yourcompany.com"
                autoCapitalize="none"
                autoComplete="off"
                spellCheck={false}
                value={domain}
                aria-invalid={error ? true : undefined}
                aria-describedby="custom-domain-help"
                onChange={(event) => {
                  setDomain(event.target.value)
                  setError("")
                }}
              />
            </div>
            <div className="space-y-2">
              <Label htmlFor="custom-domain-opens">Opens this subdomain</Label>
              <SubdomainSelect
                id="custom-domain-opens"
                value={opens}
                reservations={reservations}
                onChange={setPicked}
              />
            </div>
            <Button type="submit" disabled={!domain.trim() || adding}>
              {adding ? <LoaderCircle className="animate-spin" /> : <Plus />}
              Add domain
            </Button>
          </div>
          <p
            id="custom-domain-help"
            role={error ? "alert" : undefined}
            className={cn(
              "mt-2 text-sm",
              error ? "text-destructive" : "text-muted-foreground",
            )}
          >
            {error || (
              <>
                Visitors to your domain reach whatever tunnel is running on{" "}
                <span className="[overflow-wrap:anywhere] text-foreground">
                  {opens}.{baseDomain}
                </span>
                .
              </>
            )}
          </p>
        </form>
      )}
    </Panel>
  )
}
