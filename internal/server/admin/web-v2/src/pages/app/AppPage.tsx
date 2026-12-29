import { useEffect } from "react"
import { Route, Routes, useParams } from "react-router-dom"
import AppLayout from "@/components/AppLayout"
import { useAuthConfig } from "@/lib/auth-config"
import { openPage } from "@/lib/next"
import { useUserStore } from "@/lib/store"
import Billing from "../billing/Billing"
import AutoSignupSettings from "../auto-signup/AutoSignupSettings"
import TeamAutoSignup from "../auto-signup/TeamAutoSignup"
import NotFound from "../NotFound"
import ClientTemplate from "./ClientTemplate"
import Connect from "./Connect"
import Connections from "./Connections"
import General from "./General"
import Metrics from "./Metrics"
import MyAccount from "./MyAccount"
import Overview from "./Overview"
import CustomDomains from "./CustomDomains"
import ReservedDomains from "./ReservedDomains"
import TeamsPage from "./TeamsPage"
import TunnelAccess from "./TunnelAccess"
import UsersPage from "./UsersPage"

export default function AppPage() {
  const { team } = useParams<{ team: string }>()
  const setCurrentUser = useUserStore((state) => state.setCurrentUser)
  const { config, failed } = useAuthConfig()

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
        } else if (response.status === 401) {
          // The session ended while the page was open.
          openPage(
            `/?next=${encodeURIComponent(window.location.pathname + window.location.search)}`,
          )
        } else if (response.status === 403) {
          // Not their team. The server knows which page they can use.
          openPage("/")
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
        <Route path="/custom-domains" element={<CustomDomains />} />
        <Route path="/client-template" element={<ClientTemplate />} />
        <Route path="/tunnel-access" element={<TunnelAccess />} />
        <Route path="/my-account" element={<MyAccount />} />
        <Route path="/general" element={<General />} />
        <Route path="/users" element={<UsersPage />} />
        <Route
          path="/auto-signup"
          element={
            config?.hosted ? (
              <TeamAutoSignup />
            ) : (
              (config || failed) && <AutoSignupSettings />
            )
          }
        />
        {config?.hosted && <Route path="/teams" element={<TeamsPage />} />}
        {config?.billing_enabled && (
          <Route path="/billing" element={<Billing />} />
        )}
        <Route path="*" element={<NotFound />} />
      </Routes>
    </AppLayout>
  )
}
