import { Navigate, Outlet, useLocation } from 'react-router'
import { FullScreenMessage } from '@/components/FullScreenMessage'
import { useSession } from './api'

export function RequireAuth() {
  const { data: session, isPending, isError, refetch } = useSession()
  const location = useLocation()

  if (isPending) return <FullScreenMessage title="Connecting to Streamly" busy />
  if (isError) {
    return (
      <FullScreenMessage
        title="Can't reach the Streamly server"
        description="Check that the API is running, then try again."
        action={{ label: 'Try again', onClick: () => refetch() }}
      />
    )
  }
  if (!session) {
    const next = location.pathname + location.search
    return <Navigate to={`/login${next !== '/' ? `?next=${encodeURIComponent(next)}` : ''}`} replace />
  }
  return <Outlet />
}
