import { useBroadcasts } from '@/features/broadcasts/api'

export type TallyState = 'live' | 'warn' | 'fail' | 'idle'

/**
 * Aggregate on-air state for the top tally strip, from the broadcast list
 * (kept current by the realtime "overview" topic): any reconnecting → warn,
 * any failed → fail, any live → live.
 */
export function useSystemTally(): { state: TallyState; live: number } {
  const { data } = useBroadcasts()
  const list = data ?? []
  const live = list.filter((b) => b.status === 'live').length
  let state: TallyState = 'idle'
  if (live > 0) state = 'live'
  if (list.some((b) => b.status === 'reconnecting' || b.status === 'starting')) state = 'warn'
  if (list.some((b) => b.status === 'failed')) state = live > 0 ? 'warn' : 'fail'
  return { state, live }
}
