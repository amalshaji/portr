import SegmentedControl from "@/components/SegmentedControl"
import type { UsageRange } from "@/lib/usage"

const options = [
  { value: "24h" as const, content: "24 hours" },
  { value: "7d" as const, content: "7 days" },
  { value: "30d" as const, content: "30 days" },
]

export default function RangeControl({
  value,
  onChange,
}: {
  value: UsageRange
  onChange: (range: UsageRange) => void
}) {
  return (
    <SegmentedControl
      ariaLabel="Period"
      options={options}
      value={value}
      onChange={onChange}
    />
  )
}
