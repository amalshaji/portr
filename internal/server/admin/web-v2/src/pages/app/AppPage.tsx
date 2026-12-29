import { useEffect } from "react"
import { Route, Routes, useParams } from "react-router-dom"
import AppLayout from "@/components/AppLayout"
import { useUserStore } from "@/lib/store"
import Billing from "../billing/Billing"
import AutoSignupSettings from "../auto-signup/AutoSignupSettings"
import NotFound from "../NotFound"
import ClientTemplate from "./ClientTemplate"
import Connect from "./Connect"
import Connections from "./Connections"
import Metrics from "./Metrics"
import MyAccount from "./MyAccount"
import Overview from "./Overview"
import ReservedDomains from "./ReservedDomains"
import UsersPage from "./UsersPage"

export default function AppPage() {
  const { team } = useParams<{ team: string }>()
  const setCurrentUser = useUserStore((state) => state.setCurrentUser)
  const billingEnabled = useUserStore((state) => state.billingEnabled)
  const setBillingEnabled = useUserStore((state) => state.setBillingEnabled)

  useEffect(() => {
    fetch("/api/v1/auth/auth-config")
      .then((response) => (response.ok ? response.json() : {}))
      .then((config: { billing_enabled?: boolean }) =>
        setBillingEnabled(config.billing_enabled === true),
      )
      .catch((err) => console.error("Failed to load server settings:", err))
  }, [setBillingEnabled])

  useEffect(() => {
    if (!team) return

    const getLoggedInUser = async () => {
      try {
        const response = await fetch("/api/v1/user/me", {
          headers: {
            "Content-Type": "application/json",
            "x-team-slug": team,
          },
        })
        if (response.ok) {
          const userData = await response.json()
          setCurrentUser(userData)
        }
      } catch (err) {
        console.error("Failed to get user:", err)
      }
    }

    getLoggedInUser()
  }, [team, setCurrentUser])

  return (
    <AppLayout>
      <Routes>
        <Route path="/overview" element={<Overview />} />
        <Route path="/connect" element={<Connect />} />
        <Route path="/metrics" element={<Metrics />} />
        <Route path="/connections" element={<Connections />} />
        <Route path="/reserved-domains" element={<ReservedDomains />} />
        <Route path="/client-template" element={<ClientTemplate />} />
        <Route path="/my-account" element={<MyAccount />} />
        <Route path="/users" element={<UsersPage />} />
        <Route path="/auto-signup" element={<AutoSignupSettings />} />
        {billingEnabled && <Route path="/billing" element={<Billing />} />}
        <Route path="*" element={<NotFound />} />
      </Routes>
    </AppLayout>
  )
}
