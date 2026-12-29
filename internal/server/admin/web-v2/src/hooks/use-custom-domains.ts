import { useCallback, useEffect, useState } from "react"
import { errorText, request } from "@/lib/request"

export interface CustomDomain {
  id: number
  domain: string
  /** The reserved subdomain it opens. Empty once that was released. */
  subdomain: string
  cname_target: string
  /** The registered domain, where the DNS record goes. */
  zone: string
  /** A failing domain still works for 24 hours after `failing_since`. */
  status: "waiting" | "active" | "failing"
  failing_since: string | null
}

const API = "/custom-domains"

export function useCustomDomains(team: string) {
  /** Null while they load. */
  const [domains, setDomains] = useState<CustomDomain[] | null>(null)
  const [loadError, setLoadError] = useState("")

  const load = useCallback(async () => {
    setLoadError("")
    try {
      const { data } = await request<{ data: CustomDomain[] }>(API, { team })
      setDomains(data)
    } catch (err) {
      setLoadError(errorText(err))
    }
  }, [team])

  useEffect(() => {
    setDomains(null)
    void load()
  }, [load])

  const replace = (next: CustomDomain) =>
    setDomains(
      (was) => was && was.map((one) => (one.id === next.id ? next : one)),
    )

  const add = async (domain: string, subdomain: string) => {
    const added = await request<CustomDomain>(API, {
      method: "POST",
      team,
      body: { domain, subdomain },
    })
    setDomains((was) => [added, ...(was ?? [])])
  }

  const verify = async ({ id }: CustomDomain) =>
    replace(
      await request<CustomDomain>(`${API}/${id}/verify`, {
        method: "POST",
        team,
      }),
    )

  const setSubdomain = async ({ id }: CustomDomain, subdomain: string) =>
    replace(
      await request<CustomDomain>(`${API}/${id}`, {
        method: "PATCH",
        team,
        body: { subdomain },
      }),
    )

  const remove = async ({ id }: CustomDomain) => {
    await request(`${API}/${id}`, { method: "DELETE", team })
    setDomains((was) => was && was.filter((one) => one.id !== id))
  }

  return { domains, loadError, load, add, verify, setSubdomain, remove }
}
