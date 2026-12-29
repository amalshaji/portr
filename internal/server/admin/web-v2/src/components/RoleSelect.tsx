import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select"

/** The roles people can be given. Owners change only by handing over a team. */
export type Role = "admin" | "member"

export default function RoleSelect({
  id,
  label = "Role",
  value,
  disabled,
  onChange,
}: {
  id?: string
  label?: string
  value: Role
  disabled?: boolean
  onChange: (role: Role) => void
}) {
  return (
    <Select
      value={value}
      disabled={disabled}
      onValueChange={(role) => onChange(role as Role)}
    >
      <SelectTrigger id={id} aria-label={label} className="w-28">
        <SelectValue />
      </SelectTrigger>
      <SelectContent>
        <SelectItem value="admin">Admin</SelectItem>
        <SelectItem value="member">Member</SelectItem>
      </SelectContent>
    </Select>
  )
}
