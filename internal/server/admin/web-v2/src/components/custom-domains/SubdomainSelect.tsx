import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"
import type { ReservedSubdomain } from "@/types"

/** Picks one of the reserved subdomains. */
export default function SubdomainSelect({
  id,
  label,
  value,
  reservations,
  disabled,
  onChange,
}: {
  id?: string
  /** For when there is no visible label. */
  label?: string
  value: string
  reservations: ReservedSubdomain[]
  disabled?: boolean
  onChange: (subdomain: string) => void
}) {
  return (
    <Select value={value} disabled={disabled} onValueChange={onChange}>
      <SelectTrigger
        id={id}
        aria-label={label}
        className="w-full data-[size=default]:h-8 pointer-coarse:data-[size=default]:h-10"
      >
        <SelectValue placeholder="Pick a subdomain" />
      </SelectTrigger>
      <SelectContent>
        {reservations.map(({ subdomain }) => (
          <SelectItem key={subdomain} value={subdomain}>
            {subdomain}
          </SelectItem>
        ))}
      </SelectContent>
    </Select>
  )
}
