import { useState, type ReactNode } from "react"
import { Check, LoaderCircle } from "lucide-react"
import { Link, Navigate, useParams } from "react-router-dom"
import Command from "@/components/Command"
import SegmentedControl from "@/components/SegmentedControl"
import SignedOutPage from "@/components/SignedOutPage"
import { Button } from "@/components/ui/button"
import { useTeamOverview } from "@/hooks/use-team-overview"
import { useTeamPlanState } from "@/hooks/use-team-plan"
import {
  installCommands,
  loginCommand,
  tunnelCommand,
} from "@/lib/client-commands"
import { publicAddress } from "@/lib/connections"
import { useUserStore } from "@/lib/store"
import { cn } from "@/lib/utils"

type InstallMethod = keyof typeof installCommands

const installOptions = [
  { value: "homebrew" as const, label: "Homebrew" },
  { value: "script" as const, label: "Script" },
]

function Step({
  number,
  title,
  children,
}: {
  number: number
  title: string
  children: ReactNode
}) {
  return (
    <li className="grid grid-cols-[28px_minmax(0,1fr)] gap-4 pb-9">
      <span
        aria-hidden="true"
        className="flex size-7 items-center justify-center rounded-full border text-sm font-medium tabular-nums"
      >
        {number}
      </span>
      <div>
        <h2 className="mb-3 pt-0.5 font-medium">{title}</h2>
        {children}
      </div>
    </li>
  )
}

/** Walks a new team to its first tunnel, and notices when it runs. */
export default function FirstTunnel() {
  const { team = "" } = useParams<{ team: string }>()
  const teamName = useUserStore((state) => state.currentUser?.team?.name)
  const billing = useUserStore((state) => state.authConfig?.billing_enabled)
  const { plan, loaded } = useTeamPlanState(team)
  const { liveConnections, baseDomain } = useTeamOverview(team, 1)
  const [method, setMethod] = useState<InstallMethod>("homebrew")

  if (!loaded) return null
  if (billing && plan && !plan.plan) {
    return <Navigate replace to={`/${team}/choose-plan`} />
  }

  const live = liveConnections[0]
  const address = live && publicAddress(live, baseDomain)
  return (
    <SignedOutPage
      title="Start your first tunnel"
      description={`Three commands, then ${teamName ?? team} is online.`}
      className="max-w-[600px]"
    >
      <ol className="mt-9">
        <Step number={1} title="Install Portr">
          <div className="space-y-2">
            <SegmentedControl<InstallMethod>
              ariaLabel="Install method"
              options={installOptions}
              value={method}
              onChange={setMethod}
            />
            <Command
              command={installCommands[method]}
              copyLabel="Copy install command"
            />
          </div>
        </Step>
        <Step number={2} title="Connect it to your team">
          <Command
            command={loginCommand(window.location.host)}
            copyLabel="Copy login command"
          />
          <p className="mt-2 text-sm text-muted-foreground">
            Your browser opens to approve it.
          </p>
        </Step>
        <Step number={3} title="Share a local port">
          <Command command={tunnelCommand} copyLabel="Copy tunnel command" />
        </Step>
      </ol>
      <div
        role="status"
        className={cn(
          "flex flex-wrap items-center gap-4 rounded-xl border p-5",
          live && "border-live-ink",
        )}
      >
        {live ? (
          <Check aria-hidden="true" className="size-5 text-live-ink" />
        ) : (
          <LoaderCircle
            aria-hidden="true"
            className="size-5 animate-spin text-muted-foreground motion-reduce:animate-none"
          />
        )}
        <div className="min-w-0 flex-1 basis-56">
          <p className="font-medium [overflow-wrap:anywhere]">
            {live
              ? `${address?.replace(/^https?:\/\//, "") || "Your tunnel"} is live`
              : "Waiting for your tunnel"}
          </p>
          <p className="text-sm text-muted-foreground">
            {live
              ? "Anyone with the link can open it."
              : "This updates by itself when the command runs."}
          </p>
        </div>
        {live && (
          <Button asChild>
            <Link to={`/${team}/overview`}>Go to dashboard</Link>
          </Button>
        )}
      </div>
      {!live && (
        <Button
          variant="link"
          size="lg"
          asChild
          className="mt-3 px-0 text-muted-foreground"
        >
          <Link to={`/${team}/overview`}>Skip for now</Link>
        </Button>
      )}
    </SignedOutPage>
  )
}
