import { useCallback, useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { LoaderCircle, MoreHorizontal, Plus, UserRoundCheck } from "lucide-react";
import { Button } from "@/components/ui/button";
import Panel from "@/components/Panel";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from "@/components/ui/alert-dialog";
import DateField from "@/components/DateField";
import Notice from "@/components/Notice";
import InviteByEmailDialog from "@/components/InviteByEmailDialog";
import InviteUserDialog from "@/components/InviteUserDialog";
import RoleSelect, { type Role } from "@/components/RoleSelect";
import { useHandover } from "@/hooks/use-handover";
import { useTeamPlan } from "@/hooks/use-team-plan";
import { openPage } from "@/lib/next";
import { initials, personName } from "@/lib/people";
import { errorText, request } from "@/lib/request";
import { useCanManage, useUserStore } from "@/lib/store";
import { toast } from "sonner";
import { Pagination } from "@/components/ui/pagination";
import type { TeamInvite, TeamUser } from "@/types";

const joinedColumn = "hidden pr-6 md:table-cell";

const hostedRoles = [
  { name: "Owner", can: "Everything, including billing and deleting the team." },
  {
    name: "Admin",
    can: "Invites people, sets roles and changes team settings.",
  },
  { name: "Member", can: "Starts tunnels and reserves subdomains." },
];

const selfHostedRoles = [
  {
    name: "Superuser",
    can: "Everything on this server, including new teams and auto signup.",
  },
  {
    name: "Admin",
    can: "Adds and removes people, sets roles and changes the client template.",
  },
  { name: "Member", can: "Starts tunnels and reserves subdomains." },
];

const ranks = { owner: 0, admin: 1, member: 2 };

const displayName = ({ user }: TeamUser) => personName(user);

export default function UsersPage() {
  const { team } = useParams<{ team: string }>();
  const { currentUser } = useUserStore();
  const hosted = useUserStore((state) => state.authConfig?.hosted ?? false);
  const canPay = useUserStore(
    (state) =>
      Boolean(state.authConfig?.billing_enabled) &&
      state.currentUser?.role === "owner"
  );
  const teamPlan = useTeamPlan(team);
  const plan = teamPlan?.plan;
  const navigate = useNavigate();
  const [users, setUsers] = useState<TeamUser[]>([]);
  const [usersLoading, setUsersLoading] = useState(true);
  const [invites, setInvites] = useState<TeamInvite[]>([]);
  const { handover, load: loadHandover } = useHandover(team);
  const [promoting, setPromoting] = useState<TeamUser | null>(null);
  const [cancelling, setCancelling] = useState<TeamInvite | null>(null);
  const [inviteDialogOpen, setInviteDialogOpen] = useState(false);
  const [removing, setRemoving] = useState<TeamUser | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [currentPage, setCurrentPage] = useState(1);
  const [totalUsers, setTotalUsers] = useState(0);
  // Plans keep hosted teams small, so everyone fits on one page there.
  const usersPerPage = hosted ? 100 : 10;

  const getUsers = async (page: number) => {
    if (!team) return;

    setUsersLoading(true);
    try {
      const res = await fetch(
        `/api/v1/team/users?page=${page}&page_size=${usersPerPage}`,
        {
          headers: {
            "x-team-slug": team,
          },
        }
      );

      if (res.ok) {
        const data = await res.json();
        setUsers(data.data || []);
        setTotalUsers(data.count || 0);
      }
    } catch (error) {
      console.error("Failed to fetch users:", error);
      setUsers([]);
      setTotalUsers(0);
    } finally {
      setUsersLoading(false);
    }
  };

  useEffect(() => {
    handlePageChange(1);
  }, [team, hosted]);

  const canManage = useCanManage();

  const getInvites = useCallback(async () => {
    if (!team || !hosted || !canManage) return;
    try {
      const { data } = await request<{ data: TeamInvite[] }>("/team/invites", {
        team,
      });
      setInvites(data);
    } catch (error) {
      console.error("Failed to fetch invites:", error);
    }
  }, [team, hosted, canManage]);

  useEffect(() => {
    void getInvites();
  }, [getInvites]);

  const handlePageChange = (page: number) => {
    setCurrentPage(page);
    getUsers(page);
  };

  const handleDeleteUser = async () => {
    if (!team || !removing) return;

    setDeleting(true);
    try {
      const response = await fetch(`/api/v1/team/users/${removing.id}`, {
        method: "DELETE",
        headers: {
          "x-team-slug": team,
        },
      });

      if (response.ok) {
        if (leaving) {
          openPage("/");
          return;
        }
        toast.success(`${displayName(removing)} removed`);
        setRemoving(null);
        // A request to become the owner goes with the person.
        void loadHandover();
        // Removing the last person on a page would leave it empty.
        handlePageChange(
          users.length === 1 ? Math.max(1, currentPage - 1) : currentPage
        );
      } else {
        const { error } = await response.json().catch(() => ({}));
        toast.error(error || "Failed to remove user");
      }
    } catch (error) {
      console.error("Error deleting user:", error);
      toast.error("Failed to remove user");
    } finally {
      setDeleting(false);
    }
  };

  const changeRole = async (teamUser: TeamUser, role: Role) => {
    const previous = teamUser.role;
    const show = (shown: TeamUser["role"]) =>
      setUsers((all) =>
        all.map((user) =>
          user.id === teamUser.id ? { ...user, role: shown } : user
        )
      );
    show(role);
    try {
      await request(`/team/users/${teamUser.id}`, {
        method: "PATCH",
        team,
        body: { role },
      });
      toast.success(
        `${displayName(teamUser)} is now ${role === "admin" ? "an admin" : "a member"}`
      );
    } catch (error) {
      show(previous);
      toast.error(errorText(error));
    }
  };

  const askToOwn = async () => {
    if (!promoting) return;
    setDeleting(true);
    try {
      await request("/team/handover", {
        method: "POST",
        team,
        body: { member_id: promoting.id },
      });
      toast.success(`Request sent to ${displayName(promoting)}`);
      setPromoting(null);
    } catch (error) {
      toast.error(errorText(error));
    } finally {
      setDeleting(false);
    }
    void loadHandover();
  };

  const takeBackHandover = async () => {
    try {
      await request("/team/handover", { method: "DELETE", team });
      toast.success("Request cancelled");
    } catch (error) {
      toast.error(errorText(error));
    }
    void loadHandover();
  };

  const resendInvite = async (invite: TeamInvite) => {
    try {
      await request(`/team/invites/${invite.id}/resend`, {
        method: "POST",
        team,
      });
      toast.success(`Invite sent again to ${invite.email}`);
    } catch (error) {
      toast.error(errorText(error));
    }
    void getInvites();
  };

  const cancelInvite = async () => {
    if (!cancelling) return;
    setDeleting(true);
    try {
      await request(`/team/invites/${cancelling.id}`, {
        method: "DELETE",
        team,
      });
      toast.success("Invite cancelled");
      setCancelling(null);
    } catch (error) {
      toast.error(errorText(error));
    } finally {
      setDeleting(false);
    }
    void getInvites();
  };

  const isMe = (user: TeamUser) => user.id === currentUser?.id;
  const leaving = Boolean(removing && isMe(removing));

  /** The owner stays the owner, and nobody changes their own role. */
  const canChange = (user: TeamUser) => {
    if (!currentUser || !canManage || isMe(user)) return false;
    if (user.role === "owner") return false;
    return !user.user.is_superuser || currentUser.user.is_superuser;
  };
  const canLeave = (user: TeamUser) =>
    hosted && isMe(user) && user.role !== "owner";

  const isOwner = hosted && currentUser?.role === "owner";

  const shownUsers = hosted
    ? [...users].sort((a, b) => ranks[a.role] - ranks[b.role] || a.id - b.id)
    : users;
  const solo = plan?.id === "solo";
  const openInvites = invites.filter((invite) => !invite.expired).length;
  const roles = hosted ? hostedRoles : selfHostedRoles;

  return (
    <div className="space-y-6">
      {hosted ? (
        <InviteByEmailDialog
          team={team ?? ""}
          teamName={currentUser?.team?.name || team || ""}
          room={plan ? plan.max_people - totalUsers - openInvites : null}
          open={inviteDialogOpen}
          onOpenChange={setInviteDialogOpen}
          onInvited={() => void getInvites()}
        />
      ) : (
        <InviteUserDialog
          isOpen={inviteDialogOpen}
          setIsOpen={setInviteDialogOpen}
          onSuccess={() => getUsers(currentPage)}
        />
      )}

      {isOwner && handover && (
        <Notice
          icon={<UserRoundCheck />}
          title={`Waiting for ${handover.email} to become the owner`}
          action={
            <Button variant="outline" onClick={() => void takeBackHandover()}>
              Cancel request
            </Button>
          }
        >
          {handover.needs_payment
            ? "They need to accept and approve a new payment."
            : "They need to accept."}{" "}
          You’re the owner until then. The request works until{" "}
          {new Date(handover.expires_at).toLocaleDateString("en-GB", {
            day: "numeric",
            month: "long",
          })}
          .
        </Notice>
      )}

      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-muted-foreground">
          {usersLoading && totalUsers === 0
            ? "People who can use this team"
            : `${totalUsers} ${totalUsers === 1 ? "person" : "people"} in ${currentUser?.team?.name || team}`}
        </p>
        {canManage && (
          <Button
            onClick={() =>
              solo && canPay
                ? navigate(`/${team}/billing`)
                : setInviteDialogOpen(true)
            }
          >
            <Plus />
            Invite user
          </Button>
        )}
      </div>

      <Panel flush>
        {!usersLoading && users.length === 0 ? (
          <div className="px-6 py-14 text-center">
            <p className="font-medium">No users yet</p>
            <p className="mt-1 text-sm text-muted-foreground">
              Invite a teammate to give them access to this team.
            </p>
          </div>
        ) : (
          <Table aria-label={usersLoading ? "Loading users" : undefined}>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead>User</TableHead>
                <TableHead>Role</TableHead>
                <TableHead className={joinedColumn}>Joined</TableHead>
                <TableHead className="w-12 last:pr-2">
                  <span className="sr-only">Actions</span>
                </TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {usersLoading
                ? Array.from({ length: 5 }).map((_, index) => (
                    <TableRow key={index}>
                      <TableCell className="h-15 w-full">
                        <Skeleton className="h-4 w-full max-w-44" />
                      </TableCell>
                      <TableCell>
                        <Skeleton className="h-4 w-16" />
                      </TableCell>
                      <TableCell className={joinedColumn}>
                        <Skeleton className="h-4 w-28" />
                      </TableCell>
                      <TableCell className="last:pr-2" />
                    </TableRow>
                  ))
                : shownUsers.map((teamUser) => {
                    const { user } = teamUser;
                    return (
                      <TableRow key={teamUser.id}>
                        <TableCell className="h-15 w-full max-w-0">
                          <span className="flex items-center gap-3">
                            <span
                              aria-hidden="true"
                              className="flex size-8 shrink-0 items-center justify-center overflow-hidden rounded-full border bg-muted text-xs font-medium max-sm:hidden"
                            >
                              {user.github_user?.github_avatar_url ? (
                                <img
                                  src={user.github_user.github_avatar_url}
                                  alt=""
                                  className="size-8 object-cover"
                                />
                              ) : (
                                initials(user)
                              )}
                            </span>
                            <span className="min-w-0">
                              <span className="block truncate font-medium">
                                {displayName(teamUser)}
                              </span>
                              {displayName(teamUser) !== user.email && (
                                <span className="block truncate text-muted-foreground">
                                  {user.email}
                                </span>
                              )}
                            </span>
                          </span>
                        </TableCell>
                        <TableCell>
                          {canChange(teamUser) &&
                          teamUser.role !== "owner" &&
                          (hosted || !user.is_superuser) ? (
                            <RoleSelect
                              label={`Role of ${displayName(teamUser)}`}
                              value={teamUser.role}
                              onChange={(role) =>
                                void changeRole(teamUser, role)
                              }
                            />
                          ) : (
                            <span className="px-3 capitalize">
                              {user.is_superuser && !hosted
                                ? "Superuser"
                                : teamUser.role}
                            </span>
                          )}
                        </TableCell>
                        <TableCell className={joinedColumn}>
                          <DateField
                            date={teamUser.created_at}
                            format="D MMM YYYY"
                          />
                        </TableCell>
                        <TableCell className="last:pr-2">
                          {(canChange(teamUser) || canLeave(teamUser)) && (
                            <DropdownMenu>
                              <DropdownMenuTrigger asChild>
                                <Button
                                  variant="ghost"
                                  size="icon"
                                  className="text-muted-foreground"
                                  aria-label={`More for ${displayName(teamUser)}`}
                                >
                                  <MoreHorizontal />
                                </Button>
                              </DropdownMenuTrigger>
                              <DropdownMenuContent align="end">
                                {isOwner && !handover && (
                                  <DropdownMenuItem
                                    onSelect={() => setPromoting(teamUser)}
                                  >
                                    Make owner
                                  </DropdownMenuItem>
                                )}
                                <DropdownMenuItem
                                  variant="destructive"
                                  onSelect={() => setRemoving(teamUser)}
                                >
                                  {isMe(teamUser)
                                    ? "Leave team"
                                    : "Remove from team"}
                                </DropdownMenuItem>
                              </DropdownMenuContent>
                            </DropdownMenu>
                          )}
                        </TableCell>
                      </TableRow>
                    );
                  })}
              {!usersLoading &&
                invites.map((invite) => (
                  <TableRow key={`invite-${invite.id}`}>
                    <TableCell className="h-15 w-full max-w-0">
                      <span className="flex items-center gap-3">
                        <span
                          aria-hidden="true"
                          className="flex size-8 shrink-0 items-center justify-center rounded-full border bg-muted text-xs font-medium max-sm:hidden"
                        >
                          {initials(invite)}
                        </span>
                        <span className="min-w-0">
                          <span className="block truncate font-medium">
                            {invite.email}
                          </span>
                          <span className="block truncate text-muted-foreground">
                            {invite.expired ? "Invite expired" : "Invite pending"}
                          </span>
                        </span>
                      </span>
                    </TableCell>
                    <TableCell>
                      <span className="px-3 capitalize">{invite.role}</span>
                    </TableCell>
                    <TableCell className={joinedColumn}>
                      <span className="text-muted-foreground">Not yet</span>
                    </TableCell>
                    <TableCell className="last:pr-2">
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                          <Button
                            variant="ghost"
                            size="icon"
                            className="text-muted-foreground"
                            aria-label={`More for ${invite.email}`}
                          >
                            <MoreHorizontal />
                          </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem
                            onSelect={() => void resendInvite(invite)}
                          >
                            Send invite again
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            variant="destructive"
                            onSelect={() => setCancelling(invite)}
                          >
                            Cancel invite
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </TableCell>
                  </TableRow>
                ))}
            </TableBody>
          </Table>
        )}
      </Panel>

      {totalUsers > usersPerPage && (
        <div className="flex justify-end">
          <Pagination
            count={totalUsers}
            perPage={usersPerPage}
            currentPage={currentPage}
            onPageChange={handlePageChange}
          />
        </div>
      )}

      {solo && canPay && (
        <p className="text-muted-foreground">
          Solo is for one person. To invite someone, first move to Team under{" "}
          <Link
            to={`/${team}/billing`}
            className="text-foreground underline underline-offset-4"
          >
            Billing
          </Link>
          .
        </p>
      )}

      <Panel title="What each role can do" flush>
        <dl className="divide-y">
          {roles.map(({ name, can }) => (
            <div
              key={name}
              className="grid grid-cols-[88px_minmax(0,1fr)] gap-4 px-5 py-3 text-sm"
            >
              <dt className="font-medium">{name}</dt>
              <dd className="text-muted-foreground">{can}</dd>
            </div>
          ))}
        </dl>
      </Panel>

      <AlertDialog
        open={Boolean(removing)}
        onOpenChange={(open) => !open && !deleting && setRemoving(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle className="[overflow-wrap:anywhere]">
              {leaving
                ? `Leave ${currentUser?.team?.name || team}?`
                : `Remove ${removing && displayName(removing)}?`}
            </AlertDialogTitle>
            <AlertDialogDescription>
              {leaving
                ? "Your secret key stops working and your live tunnels close. You need a new invite to come back."
                : hosted
                  ? "Their secret key stops working and their live tunnels close."
                  : `They lose access to ${team}, their secret key stops working and the names they reserved here are released.`}
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>Cancel</AlertDialogCancel>
            <AlertDialogAction
              disabled={deleting}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={(event) => {
                event.preventDefault();
                void handleDeleteUser();
              }}
            >
              {deleting && <LoaderCircle className="animate-spin" />}
              {leaving ? "Leave team" : "Remove"}
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog
        open={Boolean(promoting)}
        onOpenChange={(open) => !open && !deleting && setPromoting(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle className="[overflow-wrap:anywhere]">
              Make {promoting && displayName(promoting)} the owner?
            </AlertDialogTitle>
            <AlertDialogDescription>
              We’ll email them to accept
              {plan && !teamPlan.given ? " and set up their own payment" : ""}. Until they do, you
              stay the owner. After that, you become an admin.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>Cancel</AlertDialogCancel>
            <AlertDialogAction
              disabled={deleting}
              onClick={(event) => {
                event.preventDefault();
                void askToOwn();
              }}
            >
              {deleting && <LoaderCircle className="animate-spin" />}
              Send request
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>

      <AlertDialog
        open={Boolean(cancelling)}
        onOpenChange={(open) => !open && !deleting && setCancelling(null)}
      >
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Cancel this invite?</AlertDialogTitle>
            <AlertDialogDescription>
              The link in the email to {cancelling?.email} will stop working.
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel disabled={deleting}>Keep invite</AlertDialogCancel>
            <AlertDialogAction
              disabled={deleting}
              className="bg-destructive text-destructive-foreground hover:bg-destructive/90"
              onClick={(event) => {
                event.preventDefault();
                void cancelInvite();
              }}
            >
              {deleting && <LoaderCircle className="animate-spin" />}
              Cancel invite
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
