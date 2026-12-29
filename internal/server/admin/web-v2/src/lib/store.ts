import { create } from 'zustand'
import type { AuthConfig, CurrentTeamUser } from '@/types'

interface UserStore {
  currentUser: CurrentTeamUser | null
  setCurrentUser: (user: CurrentTeamUser | null) => void
  /** Null until it has loaded. Read it with useAuthConfig. */
  authConfig: AuthConfig | null
  setAuthConfig: (config: AuthConfig) => void
}

export const useUserStore = create<UserStore>((set) => ({
  currentUser: null,
  setCurrentUser: (user) => set({ currentUser: user }),
  authConfig: null,
  setAuthConfig: (config) => set({ authConfig: config }),
}))
