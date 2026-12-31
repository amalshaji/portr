import { useState } from "react"
import { useParams } from "react-router-dom"
import { LoaderCircle } from "lucide-react"
import { toast } from "sonner"
import AddCustomDomain from "@/components/custom-domains/AddCustomDomain"
import CustomDomainRow from "@/components/custom-domains/CustomDomainRow"
import Panel from "@/components/Panel"
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { useCustomDomains, type CustomDomain } from "@/hooks/use-custom-domains"
import { useReservedDomains } from "@/hooks/use-reserved-domains"
import { useTeamPlan } from "@/hooks/use-team-plan"
import { errorText } from "@/lib/request"
import { useCanManage, useUserStore } from "@/lib/store"

const SETUP_DOCS = "https://portr.dev/docs/server/custom-domains"

export default function CustomDomains() {
  const { team = "" } = useParams<{ team: string }>()
  const hosted = useUserStore((state) => state.authConfig?.hosted ?? false)
  const canManage = useCanManage()
  // Null on self-hosted servers, which have no limit.
  const limit = useTeamPlan(team)?.plan?.max_custom_domains ?? null
  const names = useReservedDomains(team)
  const { domains, loadError, load, add, verify, setSubdomain, remove } =
    useCustomDomains(team)
  const [removing, setRemoving] = useState<CustomDomain | null>(null)
  const [busy, setBusy] = useState(false)

  const error = loadError || names.loadError
  const full = limit !== null && domains !== null && domains.length >= limit
  const many = limit === null ? !hosted : limit > 1

  const confirmRemove = async () => {
    if (!removing) return
    setBusy(true)
    try {
      await remove(removing)
      toast.success("Domain removed")
      setRemoving(null)
    } catch (err) {
      toast.error(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  const retry = () => {
    if (loadError) void load()
    if (names.loadError) void names.loadReservations()
  }

  return (
    <div className="space-y-6">
      <p className="max-w-[64ch] text-muted-foreground">
        Open a tunnel on your own domain.{" "}
        {limit !== null &&
          `Your plan includes ${limit === 1 ? "one" : limit}. `}
        {hosted ? (
          "Portr checks that it points here and sets up HTTPS for you."
        ) : (
          <>
            Portr checks that it points here. For HTTPS, your server’s reverse
            proxy needs{" "}
            <a
              href={SETUP_DOCS}
              target="_blank"
              rel="noreferrer"
              className="text-foreground underline underline-offset-4"
            >
              a one-time setup
            </a>
            .
          </>
        )}
      </p>

      {error ? (
        <div className="flex flex-col items-center gap-3 rounded-xl border px-5 py-10 text-center">
          <p className="text-sm text-muted-foreground">{error}</p>
          <Button variant="outline" onClick={retry}>
            Try again
          </Button>
        </div>
      ) : !domains || names.loading ? (
        <Skeleton className="h-40 w-full rounded-xl" />
      ) : (
        <>
          {canManage && !full && (
            <AddCustomDomain
              team={team}
              reservations={names.reservations}
              baseDomain={names.baseDomain}
              onAdd={add}
            />
          )}

          <Panel
            title={`Your team’s custom ${many ? "domains" : "domain"}`}
            flush
          >
            {domains.length === 0 ? (
              <p className="px-6 py-12 text-center text-muted-foreground">
                No custom domain yet.
              </p>
            ) : (
              <ul className="divide-y">
                {domains.map((domain) => (
                  <CustomDomainRow
                    key={domain.id}
                    team={team}
                    domain={domain}
                    baseDomain={names.baseDomain}
                    reservations={names.reservations}
                    canManage={canManage}
                    onVerify={() => verify(domain)}
                    onPick={(subdomain) => setSubdomain(domain, subdomain)}
                    onRemove={() => setRemoving(domain)}
                  />
                ))}
              </ul>
            )}
          </Panel>

          {canManage && full && domains.length > 0 && (
            <p className="text-sm text-muted-foreground">
              {limit === 1
                ? "To use a different domain, remove this one first."
                : "To use another domain, remove one first."}
            </p>
          )}
        </>
      )}

      <AlertDialog
        open={removing !== null}
        onOpenChange={(open) => !open && !busy && setRemoving(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle className="[overflow-wrap:anywhere]">
              Remove {removing?.domain}?
            </AlertDialogTitle>
            <AlertDialogDescription>
              Links that use it stop working.
              {removing?.subdomain &&
                ` ${removing.subdomain}.${names.baseDomain} keeps running.`}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={busy}>Cancel</AlertDialogCancel>
            <AlertDialogAction
              disabled={busy}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={(event) => {
                event.preventDefault()
                void confirmRemove()
              }}
            >
              {busy && <LoaderCircle className="animate-spin" />}
              Remove
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  )
}
