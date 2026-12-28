import { create } from 'zustand'
import type { CurrentTeamUser } from '@/types'

interface UserStore {
  currentUser: CurrentTeamUser | null
  setCurrentUser: (user: CurrentTeamUser | null) => void
  /** Only true on hosted servers that take payments. */
  billingEnabled: boolean
  setBillingEnabled: (enabled: boolean) => void
}

export const useUserStore = create<UserStore>((set) => ({
  currentUser: null,
  setCurrentUser: (user) => set({ currentUser: user }),
  billingEnabled: false,
  setBillingEnabled: (enabled) => set({ billingEnabled: enabled }),
}))
