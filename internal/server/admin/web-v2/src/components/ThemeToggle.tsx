import { Monitor, Moon, Sun } from "lucide-react"
import SegmentedControl from "@/components/SegmentedControl"
import { useThemeStore, type ThemePreference } from "@/lib/theme"

const options = [
  { value: "light" as const, label: "Light", content: <Sun /> },
  { value: "dark" as const, label: "Dark", content: <Moon /> },
  {
    value: "system" as const,
    label: "System",
    content: <Monitor />,
  },
]

export default function ThemeToggle() {
  const preference = useThemeStore((state) => state.preference)
  const setPreference = useThemeStore((state) => state.setPreference)

  return (
    <SegmentedControl<ThemePreference>
      ariaLabel="Colour theme"
      options={options}
      value={preference}
      onChange={setPreference}
    />
  )
}
