import { create } from 'zustand'
import type { AuthConfig, CurrentTeamUser, TeamPlan } from '@/types'

interface UserStore {
  currentUser: CurrentTeamUser | null
  setCurrentUser: (user: CurrentTeamUser | null) => void
  /** Null until it has loaded. Read it with useAuthConfig. */
  authConfig: AuthConfig | null
  setAuthConfig: (config: AuthConfig) => void
  /** What useTeamPlan loaded last. The plan is null when that failed. */
  teamPlan: { team: string; plan: TeamPlan | null } | null
}

export const useUserStore = create<UserStore>((set) => ({
  currentUser: null,
  setCurrentUser: (user) => set({ currentUser: user }),
  authConfig: null,
  setAuthConfig: (config) => set({ authConfig: config }),
  teamPlan: null,
}))

/** Whether the person may change this team: its owner, admins and superusers. */
export const useCanManage = () =>
  useUserStore(
    ({ currentUser }) =>
      currentUser !== null &&
      (currentUser.role !== "member" || currentUser.user.is_superuser),
  )
