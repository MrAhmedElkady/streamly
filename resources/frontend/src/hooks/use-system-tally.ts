export type TallyState = 'live' | 'warn' | 'fail' | 'idle'

/**
 * Aggregate on-air state for the top tally strip.
 * Phase 2 has no broadcasts, so this is honestly idle. Phase 3 derives it
 * from the realtime "overview" topic (any live → live, any reconnecting →
 * warn, any failed in the last 5 minutes → fail).
 */
export function useSystemTally(): { state: TallyState; live: number } {
  return { state: 'idle', live: 0 }
}
