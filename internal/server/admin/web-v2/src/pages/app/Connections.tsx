import { useState, useEffect } from "react";
import { Link, useParams } from "react-router-dom";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Button } from "@/components/ui/button";
import ConnectionType from "@/components/ConnectionType";
import ConnectionAddress from "@/components/ConnectionAddress";
import Panel from "@/components/Panel";
import SegmentedControl from "@/components/SegmentedControl";
import StatusDot from "@/components/StatusDot";
import { Pagination } from "@/components/ui/pagination";
import { Skeleton } from "@/components/ui/skeleton";
import { dayAndTime, relativeTime, shortDuration } from "@/lib/humanize";
import { personName } from "@/lib/people";
import { cn, updateQueryParam } from "@/lib/utils";
import type { Connection } from "@/types";

const filters = [
  { value: "recent" as const, label: "All" },
  { value: "active" as const, label: "Active" },
];

// Phones show the address, its age and its duration. Wider screens add the rest.
const typeColumn = "max-sm:hidden xl:w-[11%]";
// The address takes the spare width and is cut short before the others are.
// Wide screens have room to space the columns evenly instead.
const tableClass = "xl:table-fixed";
const routeColumn = "w-full max-w-0 max-sm:pl-5 xl:w-1/3";
const openedColumn = "hidden md:table-cell";
const durationColumn = "max-sm:pr-5 max-sm:text-right xl:w-[15%]";
const openedByColumn = "hidden truncate sm:table-cell";

const columns = [
  { label: "Type", className: typeColumn },
  { label: "Route", className: routeColumn },
  { label: "Opened", className: openedColumn },
  { label: "Duration", className: durationColumn },
  { label: "Opened by", className: openedByColumn },
];

const tableHead = (
  <TableHeader>
    <TableRow className="hover:bg-transparent">
      {columns.map(({ label, className }) => (
        <TableHead key={label} className={className}>
          {label}
        </TableHead>
      ))}
    </TableRow>
  </TableHeader>
);

type ConnectionFilter = (typeof filters)[number]["value"];

export default function Connections() {
  const { team } = useParams<{ team: string }>();
  const [connections, setConnections] = useState<Connection[]>([]);
  const [connectionsLoading, setConnectionsLoading] = useState(true);

  const urlParams = new URLSearchParams(window.location.search);
  const [connectionType, setConnectionType] = useState<ConnectionFilter>(
    urlParams.get("type") === "active" ? "active" : "recent"
  );
  const [pageNo, setPageNo] = useState(
    parseInt(urlParams.get("page") || "1", 10) || 1
  );
  const [pageSize, setPageSize] = useState(
    parseInt(urlParams.get("page_size") || "10", 10) || 10
  );
  const [totalItems, setTotalItems] = useState(0);
  const [baseDomain, setBaseDomain] = useState("");

  const getConnections = async (
    type: string = "recent",
    pageNoStr: string = "1",
    pageSizeStr: string = "10"
  ) => {
    if (!team) return;

    setConnectionsLoading(true);
    try {
      const res = await fetch(
        `/api/v1/connections/?type=${type}&page=${pageNoStr}&page_size=${pageSizeStr}`,
        {
          headers: {
            "x-team-slug": team,
          },
        }
      );

      if (res.ok) {
        const data = await res.json();
        setConnections(data.data || []);
        setTotalItems(data.count || 0);
        setBaseDomain(data.base_domain || "");
      }
    } catch (error) {
      console.error("Failed to fetch connections:", error);
      setConnections([]);
      setTotalItems(0);
    } finally {
      setConnectionsLoading(false);
    }
  };

  useEffect(() => {
    updateQueryParam(urlParams, "type", connectionType);
    updateQueryParam(urlParams, "page", pageNo.toString());
    updateQueryParam(urlParams, "page_size", pageSize.toString());
    getConnections(connectionType, pageNo.toString(), pageSize.toString());
  }, [connectionType, pageNo, pageSize, team]);

  const isActive = (connection: Connection) => connection.status === "active";

  const opened = (connection: Connection) =>
    isActive(connection)
      ? relativeTime(connection.created_at)
      : dayAndTime(connection.created_at);

  const duration = (connection: Connection) => {
    if (isActive(connection)) return "Live";
    if (!connection.started_at || !connection.closed_at) return "—";
    return shortDuration(
      new Date(connection.closed_at).getTime() -
        new Date(connection.started_at).getTime()
    );
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <SegmentedControl<ConnectionFilter>
          ariaLabel="Filter connections"
          options={filters}
          value={connectionType}
          onChange={(value) => {
            setConnectionType(value);
            setPageNo(1);
          }}
        />

        <div className="flex items-center gap-2">
          <Label htmlFor="page-size" className="font-normal text-muted-foreground">
            Rows
          </Label>
          <Select
            value={pageSize.toString()}
            onValueChange={(value) => {
              setPageSize(parseInt(value, 10));
              setPageNo(1);
            }}
          >
            <SelectTrigger className="w-20 data-[size=default]:h-9" id="page-size">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="10">10</SelectItem>
              <SelectItem value="25">25</SelectItem>
              <SelectItem value="50">50</SelectItem>
              <SelectItem value="100">100</SelectItem>
            </SelectContent>
          </Select>
        </div>
      </div>

      <Panel flush>
        {connectionsLoading ? (
          <Table aria-label="Loading connections" className={tableClass}>
            {tableHead}
            <TableBody>
              {Array.from({ length: pageSize }).map((_, index) => (
                <TableRow key={index}>
                  {columns.map(({ label, className }) => (
                    <TableCell key={label} className={cn("h-13", className)}>
                      <Skeleton className="h-4 w-full max-w-40" />
                    </TableCell>
                  ))}
                </TableRow>
              ))}
            </TableBody>
          </Table>
        ) : connections.length === 0 ? (
          <div className="px-6 py-14 text-center">
            <p className="font-medium">
              {connectionType === "active"
                ? "No tunnels are running"
                : "No connections yet"}
            </p>
            <p className="mx-auto mt-1 max-w-sm text-sm text-muted-foreground">
              {connectionType === "active"
                ? "Connections appear here while a tunnel is open."
                : "Start a tunnel from the Portr client and it shows up here."}
            </p>
            {connectionType !== "active" && (
              <Button asChild variant="outline" className="mt-5">
                <Link to={`/${team}/connect`}>Set up the client</Link>
              </Button>
            )}
          </div>
        ) : (
          <Table className={tableClass}>
            {tableHead}
            <TableBody>
              {connections.map((connection) => (
                <TableRow key={connection.id}>
                  <TableCell className={typeColumn}>
                    <ConnectionType type={connection.type} />
                  </TableCell>
                  <TableCell className={cn("h-13", routeColumn)}>
                    <span className="flex items-center gap-2.5">
                      <StatusDot live={isActive(connection)} />
                      <span className="truncate">
                        <ConnectionAddress
                          connection={connection}
                          baseDomain={baseDomain}
                        />
                      </span>
                    </span>
                    <span className="ml-[18px] block text-xs text-muted-foreground md:hidden">
                      {opened(connection)}
                    </span>
                  </TableCell>
                  <TableCell
                    className={cn(
                      "text-muted-foreground tabular-nums",
                      openedColumn
                    )}
                  >
                    <time
                      dateTime={connection.created_at}
                      title={new Date(connection.created_at).toLocaleString()}
                    >
                      {opened(connection)}
                    </time>
                  </TableCell>
                  <TableCell
                    className={cn(
                      "text-muted-foreground tabular-nums",
                      durationColumn
                    )}
                  >
                    {duration(connection)}
                  </TableCell>
                  <TableCell className={openedByColumn}>
                    {personName(connection.created_by.user)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </Panel>

      {totalItems > 0 && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className="text-sm text-muted-foreground tabular-nums">
            {(pageNo - 1) * pageSize + 1} to{" "}
            {Math.min(pageNo * pageSize, totalItems)} of {totalItems}
          </p>
          <Pagination
            count={totalItems}
            perPage={pageSize}
            currentPage={pageNo}
            onPageChange={setPageNo}
          />
        </div>
      )}
    </div>
  );
}
