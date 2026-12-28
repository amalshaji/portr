import { useEffect, useState } from 'react'
import type { AuthConfig } from '@/types'

/** How this server handles sign-in and signup. Null until it has loaded. */
export function useAuthConfig() {
  const [config, setConfig] = useState<AuthConfig | null>(null)

  useEffect(() => {
    const controller = new AbortController()

    const load = async () => {
      try {
        const res = await fetch('/api/v1/auth/auth-config', {
          signal: controller.signal,
        })
        if (res.ok) setConfig(await res.json())
      } catch (error) {
        if (controller.signal.aborted) return
        console.error('Failed to get auth config:', error)
      }
    }

    void load()
    return () => controller.abort()
  }, [])

  return config
}
