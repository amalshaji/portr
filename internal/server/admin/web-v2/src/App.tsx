import { useEffect } from 'react'
import { BrowserRouter, Routes, Route } from 'react-router-dom'
import { Toaster } from 'sonner'
import { startThemeSync, useThemeStore } from '@/lib/theme'
import HomePage from './pages/home/HomePage'
import LinkAccount from './pages/home/LinkAccount'
import AcceptInvite from './pages/invite/AcceptInvite'
import NewTeam from './pages/new-team/NewTeam'
import CliLoginPage from './pages/cli/CliLoginPage'
import ReportAbuse from './pages/report-abuse/ReportAbuse'
import AppPage from './pages/app/AppPage'
import NotFound from './pages/NotFound'

function App() {
  const resolved = useThemeStore((state) => state.resolved)

  useEffect(() => startThemeSync(), [])

  return (
    <BrowserRouter>
      <Toaster position="top-right" theme={resolved} />
      <Routes>
        <Route path="/" element={<HomePage />} />
        <Route path="/signup" element={<HomePage signUp />} />
        <Route path="/link-account" element={<LinkAccount />} />
        <Route path="/invite" element={<AcceptInvite />} />
        <Route path="/new-team" element={<NewTeam />} />
        <Route path="/report-abuse" element={<ReportAbuse />} />
        <Route path="/cli/login" element={<CliLoginPage />} />
        <Route path="/:team/*" element={<AppPage />} />
        <Route path="*" element={<NotFound />} />
      </Routes>
    </BrowserRouter>
  )
}

export default App
