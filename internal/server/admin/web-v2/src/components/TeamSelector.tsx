import { useState, useEffect } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { Plus } from "lucide-react";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectSeparator,
  SelectTrigger,
} from "@/components/ui/select";
import { useSidebar } from "@/components/ui/sidebar";
import { useUserStore } from "@/lib/store";
import type { Team } from "@/types";

const NEW_TEAM = "+new";

export default function TeamSelector({ onNewTeam }: { onNewTeam: () => void }) {
  const { setOpenMobile } = useSidebar();
  const navigate = useNavigate();
  const hosted = useUserStore((state) => state.authConfig?.hosted ?? false);
  const isSuperuser = useUserStore(
    (state) => state.currentUser?.user.is_superuser ?? false
  );
  // The same rule the server applies.
  const canCreate = hosted || isSuperuser;
  const { team: currentTeamSlug } = useParams<{ team: string }>();
  const [loadedTeams, setTeams] = useState<Team[]>([]);
  // Someone may have just renamed the team they are in.
  const renamed = useUserStore((state) => state.currentUser?.team);
  const teams = loadedTeams.map((team) =>
    renamed?.id === team.id ? { ...team, name: renamed.name } : team
  );
  const currentTeam = teams.find((team) => team.slug === currentTeamSlug);

  useEffect(() => {
    const getMyTeams = async () => {
      try {
        const response = await fetch("/api/v1/user/me/teams", {
          headers: {
            "Content-Type": "application/json",
          },
        });
        if (response.ok) {
          // Null once they have left their last team.
          setTeams((await response.json()) ?? []);
        }
      } catch (error) {
        console.error("Failed to fetch teams:", error);
      }
    };

    getMyTeams();
  }, [currentTeamSlug]);

  const switchTeams = (value: string) => {
    if (value === NEW_TEAM) {
      setOpenMobile(false);
      // Hosted teams have their own page, because they need a plan next.
      if (hosted) navigate("/new-team");
      else onNewTeam();
      return;
    }
    window.location.href = `/${value}/overview`;
  };

  return (
    <Select value={currentTeamSlug} onValueChange={switchTeams}>
      <SelectTrigger
        aria-label="Switch team"
        className="w-full border-sidebar-border bg-background px-2.5 shadow-none hover:bg-sidebar-accent focus-visible:ring-2 data-[size=default]:h-12 pointer-coarse:data-[size=default]:h-12 group-data-[collapsible=icon]:size-9! group-data-[collapsible=icon]:justify-center group-data-[collapsible=icon]:px-1! group-data-[collapsible=icon]:[&>svg]:hidden"
      >
        <div className="flex min-w-0 items-center gap-2.5">
          <div className="flex size-7 shrink-0 items-center justify-center rounded-md bg-sidebar-primary text-sidebar-primary-foreground">
            <span className="text-[11px] font-semibold">
              {currentTeam?.name?.slice(0, 2).toUpperCase() || "TE"}
            </span>
          </div>
          <div className="min-w-0 text-left group-data-[collapsible=icon]:hidden">
            <span className="block truncate text-sm font-medium leading-4">
              {currentTeam?.name || "Select team"}
            </span>
            <span className="block truncate text-xs leading-4 text-muted-foreground">
              {currentTeamSlug || "workspace"}
            </span>
          </div>
        </div>
      </SelectTrigger>
      <SelectContent className="p-0">
        <div className="px-2 py-1.5 text-xs text-muted-foreground">Your teams</div>
        {teams.map((team) => (
          <SelectItem key={team.id} value={team.slug}>
            <div className="flex items-center gap-2">
              <div className="flex size-6 items-center justify-center rounded-md bg-muted">
                <span className="text-[11px] font-semibold">
                  {team.name.slice(0, 2).toUpperCase()}
                </span>
              </div>
              <span>{team.name}</span>
            </div>
          </SelectItem>
        ))}
        {canCreate && (
          <>
            <SelectSeparator />
            <SelectItem value={NEW_TEAM}>
              <div className="flex items-center gap-2">
                <span className="flex size-6 items-center justify-center">
                  <Plus className="size-4" />
                </span>
                New team
              </div>
            </SelectItem>
          </>
        )}
      </SelectContent>
    </Select>
  );
}
