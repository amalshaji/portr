import { useState, useEffect } from "react";
import { useParams } from "react-router-dom";
import { LoaderCircle, MoreHorizontal, Plus } from "lucide-react";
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
import InviteUserDialog from "@/components/InviteUserDialog";
import { useUserStore } from "@/lib/store";
import { toast } from "sonner";
import { Pagination } from "@/components/ui/pagination";
import type { TeamUser } from "@/types";

const joinedColumn = "hidden pr-6 md:table-cell";

const roles = [
  {
    name: "Superuser",
    can: "Everything on this server, including new teams and auto signup.",
  },
  {
    name: "Admin",
    can: "Adds and removes people and changes the client template.",
  },
  { name: "Member", can: "Starts tunnels and reserves subdomains." },
];

const displayName = ({ user }: TeamUser) =>
  user.first_name
    ? `${user.first_name} ${user.last_name || ""}`.trim()
    : user.email;

export default function UsersPage() {
  const { team } = useParams<{ team: string }>();
  const { currentUser } = useUserStore();
  const [users, setUsers] = useState<TeamUser[]>([]);
  const [usersLoading, setUsersLoading] = useState(true);
  const [inviteDialogOpen, setInviteDialogOpen] = useState(false);
  const [removing, setRemoving] = useState<TeamUser | null>(null);
  const [deleting, setDeleting] = useState(false);
  const [currentPage, setCurrentPage] = useState(1);
  const [totalUsers, setTotalUsers] = useState(0);
  const usersPerPage = 10;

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
  }, [team]);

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
        toast.success(`${displayName(removing)} removed`);
        setRemoving(null);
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

  const canManage = Boolean(currentUser) && currentUser?.role !== "member";

  const canDeleteUser = (user: TeamUser) => {
    if (!currentUser || !canManage) return false;
    if (user.id === currentUser.id) return false;
    if (user.user.is_superuser && !currentUser.user.is_superuser) return false;
    return true;
  };

  return (
    <div className="space-y-6">
      <InviteUserDialog
        isOpen={inviteDialogOpen}
        setIsOpen={setInviteDialogOpen}
        onSuccess={() => getUsers(currentPage)}
      />

      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-muted-foreground">
          {usersLoading && totalUsers === 0
            ? "People who can use this team"
            : `${totalUsers} ${totalUsers === 1 ? "person" : "people"} in ${team}`}
        </p>
        {canManage && (
          <Button onClick={() => setInviteDialogOpen(true)}>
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
                <TableHead className="w-12">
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
                      <TableCell />
                    </TableRow>
                  ))
                : users.map((teamUser) => {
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
                                displayName(teamUser).charAt(0).toUpperCase()
                              )}
                            </span>
                            <span className="min-w-0">
                              <span className="block truncate font-medium">
                                {displayName(teamUser)}
                              </span>
                              {user.first_name && (
                                <span className="block truncate text-muted-foreground">
                                  {user.email}
                                </span>
                              )}
                            </span>
                          </span>
                        </TableCell>
                        <TableCell className="capitalize">
                          {user.is_superuser ? "Superuser" : teamUser.role}
                        </TableCell>
                        <TableCell className={joinedColumn}>
                          <DateField
                            date={teamUser.created_at}
                            format="DD MMM YYYY"
                          />
                        </TableCell>
                        <TableCell>
                          {canDeleteUser(teamUser) && (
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
                                <DropdownMenuItem
                                  variant="destructive"
                                  onSelect={() => setRemoving(teamUser)}
                                >
                                  Remove from team
                                </DropdownMenuItem>
                              </DropdownMenuContent>
                            </DropdownMenu>
                          )}
                        </TableCell>
                      </TableRow>
                    );
                  })}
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
              Remove {removing && displayName(removing)}?
            </AlertDialogTitle>
            <AlertDialogDescription>
              They lose access to {team}, their secret key stops working and the
              names they reserved here are released.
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
              Remove
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
