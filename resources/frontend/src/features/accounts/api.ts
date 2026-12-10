import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from '@/lib/api'
import type { AccountRole, AccountRow, Plan } from '@/types/api'

export const accountsKey = ['accounts'] as const
export const plansKey = ['plans'] as const

export const ROLES: { value: AccountRole; label: string; hint: string }[] = [
  { value: 'customer', label: 'Customer', hint: 'Sees only their own sources, destinations, broadcasts and media, within their plan.' },
  { value: 'admin', label: 'Admin', hint: 'Staff: sees and runs every account’s broadcasts and the servers; can’t manage accounts.' },
  { value: 'operator', label: 'Operator', hint: 'Staff: runs broadcasts and edits content for every account; no settings.' },
  { value: 'viewer', label: 'Viewer', hint: 'Staff: read-only.' },
  { value: 'owner', label: 'Owner', hint: 'Everything, including accounts and plans.' },
]

const TEAM_LABEL: Partial<Record<AccountRole, string>> = { team_operator: 'Team operator', team_viewer: 'Team viewer' }

export const roleLabel = (r: AccountRole) => ROLES.find((x) => x.value === r)?.label ?? TEAM_LABEL[r] ?? r

export function useAccounts() {
  return useQuery({ queryKey: accountsKey, queryFn: () => api.get<AccountRow[]>('accounts') })
}

export function usePlans() {
  return useQuery({ queryKey: plansKey, queryFn: () => api.get<Plan[]>('plans') })
}

export interface AccountPayload {
  name: string
  email: string
  password?: string
  role: AccountRole
  plan_id: string | null
  expires_at?: string | null
  disabled?: boolean
  notes: string
}

export function useSaveAccount(id?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (p: AccountPayload) => (id ? api.put<AccountRow>(`accounts/${id}`, p) : api.post<AccountRow>('accounts', p)),
    onSuccess: () => qc.invalidateQueries({ queryKey: accountsKey }),
  })
}

export function useRenewAccount() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: ({ id, days }: { id: string; days?: number }) => api.post<{ expires_at: string }>(`accounts/${id}/renew`, { days: days ?? 0 }),
    onSuccess: () => qc.invalidateQueries({ queryKey: accountsKey }),
  })
}

export function useDeleteAccount() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.delete(`accounts/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: accountsKey }),
  })
}

export type PlanPayload = Omit<Plan, 'id'>

export function useSavePlan(id?: string) {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (p: PlanPayload) => (id ? api.put<Plan>(`plans/${id}`, p) : api.post<Plan>('plans', p)),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: plansKey })
      qc.invalidateQueries({ queryKey: accountsKey })
    },
  })
}

export function useDeletePlan() {
  const qc = useQueryClient()
  return useMutation({
    mutationFn: (id: string) => api.delete(`plans/${id}`),
    onSuccess: () => qc.invalidateQueries({ queryKey: plansKey }),
  })
}

/** "Unlimited" for 0, else the number with its unit. */
export function limit(n: number, unit = '') {
  return n > 0 ? `${n.toLocaleString()}${unit}` : 'Unlimited'
}

export function bytes(n: number) {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(1)} GB`
  return `${Math.round(n / (1 << 20))} MB`
}
