import { useState, type ReactNode } from "react"
import { ExternalLink, RefreshCw } from "lucide-react"
import Command from "@/components/Command"
import Panel from "@/components/Panel"
import SegmentedControl from "@/components/SegmentedControl"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import type { SetupState } from "@/hooks/use-team-overview"

type InstallMethod = "script" | "homebrew"
type ConnectMethod = "browser" | "key"

const installCommands: Record<InstallMethod, string> = {
  script: "curl -sSf https://install.portr.dev | sh",
  homebrew: "brew install amalshaji/taps/portr",
}

const installOptions = [
  { value: "script" as const, label: "Install script" },
  { value: "homebrew" as const, label: "Homebrew" },
]

const connectOptions = [
  { value: "browser" as const, label: "Browser" },
  { value: "key" as const, label: "Secret key" },
]

// The client goes to this server when no other one is named.
const defaultServer = "app.portr.dev"

const loginCommand = (host: string) =>
  host === defaultServer
    ? "portr auth login"
    : `portr auth login --remote ${host}`

function Step({
  title,
  description,
  action,
  children,
}: {
  title: string
  description: string
  action?: ReactNode
  children: ReactNode
}) {
  return (
    <li className="p-5">
      <div className="mb-4 flex flex-wrap items-end justify-between gap-3">
        <div>
          <h3 className="font-medium">{title}</h3>
          <p className="mt-0.5 text-sm text-muted-foreground">{description}</p>
        </div>
        {action}
      </div>
      {children}
    </li>
  )
}

interface GuidedSetupProps {
  team?: string
  setupState: SetupState
  setupScript: string
  onRetry: () => void
}

/** Install, connect, start: shared by the first-run overview and Connect. */
export default function GuidedSetup({
  team,
  setupState,
  setupScript,
  onRetry,
}: GuidedSetupProps) {
  const [installMethod, setInstallMethod] = useState<InstallMethod>("script")
  const [connectMethod, setConnectMethod] = useState<ConnectMethod>("browser")

  return (
    <Panel title="Connect the Portr client" flush>
      <ol className="divide-y">
        <Step
          title="1. Install the client"
          description="Pick the method that matches the machine you develop on."
          action={
            <SegmentedControl<InstallMethod>
              ariaLabel="Install method"
              options={installOptions}
              value={installMethod}
              onChange={setInstallMethod}
            />
          }
        >
          <Command
            command={installCommands[installMethod]}
            copyLabel="Copy install command"
          />
          <a
            href="https://github.com/amalshaji/portr/releases"
            target="_blank"
            rel="noopener noreferrer"
            className="mt-2 inline-flex h-9 items-center gap-1.5 text-sm text-muted-foreground hover:text-foreground hover:underline"
          >
            Prefer a binary? Open GitHub releases
            <ExternalLink className="size-3.5" />
          </a>
        </Step>

        <Step
          title="2. Connect this team"
          description={
            connectMethod === "browser"
              ? "Your browser opens, and you approve it there. Run it once per machine."
              : `For a machine without a browser. Signs the client in to ${team || "your team"}. Keep it to yourself because it contains your secret key.`
          }
          action={
            <SegmentedControl<ConnectMethod>
              ariaLabel="Connect method"
              options={connectOptions}
              value={connectMethod}
              onChange={setConnectMethod}
            />
          }
        >
          {connectMethod === "browser" ? (
            <Command
              command={loginCommand(window.location.host)}
              copyLabel="Copy login command"
            />
          ) : (
            <div aria-live="polite">
              {setupState === "loading" && <Skeleton className="h-10 w-full" />}

              {setupState === "ready" && (
                <Command command={setupScript} copyLabel="Copy setup command" />
              )}

              {setupState === "error" && (
                <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-destructive/40 p-4">
                  <div>
                    <p className="text-sm font-medium">
                      Setup command unavailable
                    </p>
                    <p className="mt-0.5 text-sm text-muted-foreground">
                      Check the server connection, then generate it again.
                    </p>
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    aria-label="Retry setup command"
                    onClick={onRetry}
                  >
                    <RefreshCw />
                    Retry
                  </Button>
                </div>
              )}
            </div>
          )}
        </Step>

        <Step
          title="3. Start a tunnel"
          description="Run portr -h to see every tunnel command."
        >
          <Command command="portr http 3000" copyLabel="Copy tunnel command" />
        </Step>
      </ol>
    </Panel>
  )
}
