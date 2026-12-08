import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '@/lib/api'
import type { Session } from '@/types/api'
import type { LoginInput } from './schemas'

export const sessionKey = ['auth', 'session'] as const

/** The current session, or null when signed out. */
export function useSession() {
  return useQuery({
    queryKey: sessionKey,
    queryFn: async () => {
      try {
        return await api.get<Session>('auth/me')
      } catch (err) {
        if (err instanceof ApiError && err.status === 401) return null
        throw err
      }
    },
    staleTime: 60_000,
    retry: false,
  })
}

export function useLogin() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (input: LoginInput) => api.post<Session>('auth/login', input),
    onSuccess: (session) => qc.setQueryData(sessionKey, session),
  })
}

export function useLogout() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: () => api.post('auth/logout'),
    onSettled: () => {
      qc.clear()
      qc.setQueryData(sessionKey, null)
    },
  })
}

export function useCan(permission: string) {
  const { data } = useSession()
  const granted = data?.permissions ?? []
  return granted.includes('*') || granted.includes(permission)
}
