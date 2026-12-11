import { createBrowserRouter, RouterProvider } from 'react-router'
import { RequireAuth } from '@/features/auth/RequireAuth'
import { useApplyPreferences } from '@/hooks/use-apply-preferences'
import { AppShell } from '@/layouts/AppShell'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { OverviewPage } from '@/pages/OverviewPage'
import { RouteError } from '@/pages/RouteError'

// Pages other than the overview load on first visit, so the first screen
// does not pay for the studio editor or the chart library.
function page<M extends Record<string, unknown>>(load: () => Promise<M>, name: keyof M & string) {
  return async () => ({ Component: (await load())[name] as React.ComponentType })
}

const router = createBrowserRouter([
  { path: '/login', lazy: page(() => import('@/features/auth/LoginPage'), 'LoginPage') },
  {
    element: <RequireAuth />,
    children: [
      {
        element: <AppShell />,
        children: [
          {
            errorElement: <RouteError />,
            children: [
          { index: true, element: <OverviewPage /> },
          { path: 'broadcasts', lazy: page(() => import('@/features/broadcasts/BroadcastsPage'), 'BroadcastsPage') },
          { path: 'broadcasts/:id', lazy: page(() => import('@/features/broadcasts/BroadcastDetailPage'), 'BroadcastDetailPage') },
          { path: 'studio', lazy: page(() => import('@/features/studio/StudioListPage'), 'StudioListPage') },
              { path: 'studio/:id', lazy: page(() => import('@/features/studio/StudioEditor'), 'StudioEditor') },
          { path: 'schedules', lazy: page(() => import('@/features/schedules/SchedulesPage'), 'SchedulesPage') },
          { path: 'sources', lazy: page(() => import('@/features/sources/SourcesPage'), 'SourcesPage') },
          { path: 'playlists', lazy: page(() => import('@/features/playlists/PlaylistsPage'), 'PlaylistsPage') },
          { path: 'destinations', lazy: page(() => import('@/features/destinations/DestinationsPage'), 'DestinationsPage') },
          { path: 'media', lazy: page(() => import('@/features/media/MediaPage'), 'MediaPage') },
          { path: 'servers', lazy: page(() => import('@/features/servers/ServersPage'), 'ServersPage') },
          { path: 'analytics', lazy: page(() => import('@/features/analytics/AnalyticsPage'), 'AnalyticsPage') },
          { path: 'api-docs', lazy: page(() => import('@/features/docs/ApiDocsPage'), 'ApiDocsPage') },
          { path: 'accounts', lazy: page(() => import('@/features/accounts/AccountsPage'), 'AccountsPage') },
          { path: 'settings', lazy: page(() => import('@/features/settings/SettingsPage'), 'SettingsPage') },
          { path: '*', element: <NotFoundPage /> },
            ],
          },
        ],
      },
    ],
  },
])

export default function App() {
  useApplyPreferences()
  return <RouterProvider router={router} />
}
