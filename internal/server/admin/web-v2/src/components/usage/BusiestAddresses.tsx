import UsageAddress from "@/components/usage/UsageAddress"
import UsagePanel from "@/components/usage/UsagePanel"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table"
import { useUsage } from "@/hooks/use-usage"
import { failsOften, failureRate, type UsageRange } from "@/lib/usage"
import { cn } from "@/lib/utils"

/** The addresses with the most requests, on Overview. */
export default function BusiestAddresses({
  team,
  range,
  baseDomain,
}: {
  team: string
  range: UsageRange
  baseDomain: string
}) {
  const usage = useUsage(team, range, "address")

  return (
    <UsagePanel title="Busiest addresses" usage={usage}>
      {(report) => {
        const rows = report.rows.filter((row) => row.address).slice(0, 5)
        if (rows.length === 0) {
          return (
            <p className="px-6 py-12 text-center text-muted-foreground">
              No requests in this period.
            </p>
          )
        }
        return (
          <Table>
            <TableHeader>
              <TableRow className="hover:bg-transparent">
                <TableHead>Address</TableHead>
                <TableHead className="text-right">Requests</TableHead>
                <TableHead className="text-right">Failed</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {rows.map((row) => (
                <TableRow key={row.address}>
                  <TableCell className="h-13 w-full max-w-0 truncate font-medium">
                    <UsageAddress
                      address={row.address ?? ""}
                      baseDomain={baseDomain}
                    />
                  </TableCell>
                  <TableCell className="text-right tabular-nums">
                    {row.requests.toLocaleString()}
                  </TableCell>
                  <TableCell
                    className={cn(
                      "text-right tabular-nums",
                      failsOften(row)
                        ? "font-medium text-destructive"
                        : "text-muted-foreground",
                    )}
                  >
                    {failureRate(row)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )
      }}
    </UsagePanel>
  )
}
