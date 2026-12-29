import { useEffect, useState } from "react"
import { useUserStore } from "@/lib/store"
import type { AuthConfig } from "@/types"

/** How this server lets people in. The config is null until it has loaded. */
export function useAuthConfig(): {
  config: AuthConfig | null
  failed: boolean
} {
  const config = useUserStore((state) => state.authConfig)
  const setConfig = useUserStore((state) => state.setAuthConfig)
  const [failed, setFailed] = useState(false)

  useEffect(() => {
    if (config) return
    let current = true
    fetch("/api/v1/auth/auth-config")
      .then((response) => {
        if (!response.ok) throw new Error(`Status ${response.status}`)
        return response.json()
      })
      .then((loaded: AuthConfig) => current && setConfig(loaded))
      .catch((err) => {
        console.error("Failed to load server settings:", err)
        if (current) setFailed(true)
      })
    return () => {
      current = false
    }
  }, [config, setConfig])

  return { config, failed }
}
