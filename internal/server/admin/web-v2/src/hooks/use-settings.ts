import { visibleSettings } from "@/lib/navigation"
import { useCanManage, useUserStore } from "@/lib/store"

/** The settings pages that the signed-in person can open. */
export function useSettings() {
  const isSuperuser = useUserStore(
    (state) => state.currentUser?.user.is_superuser ?? false,
  )
  const canManage = useCanManage()
  const canPay = useUserStore(
    (state) => Boolean(state.authConfig?.billing_enabled) &&
      state.currentUser?.role === "owner",
  )
  const hosted = useUserStore((state) => state.authConfig?.hosted ?? false)
  return visibleSettings({ isSuperuser, canManage, canPay, hosted })
}
