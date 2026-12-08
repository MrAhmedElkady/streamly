import { createBrowserRouter, RouterProvider } from 'react-router'
import { LoginPage } from '@/features/auth/LoginPage'
import { RequireAuth } from '@/features/auth/RequireAuth'
import { SettingsPage } from '@/features/settings/SettingsPage'
import { useApplyPreferences } from '@/hooks/use-apply-preferences'
import { AppShell } from '@/layouts/AppShell'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { OverviewPage } from '@/pages/OverviewPage'
import { RouteError } from '@/pages/RouteError'
import { BroadcastDetailPage } from '@/features/broadcasts/BroadcastDetailPage'
import { BroadcastsPage } from '@/features/broadcasts/BroadcastsPage'
import { DestinationsPage } from '@/features/destinations/DestinationsPage'
import { MediaPage } from '@/features/media/MediaPage'
import { StudioEditor } from '@/features/studio/StudioEditor'
import { StudioListPage } from '@/features/studio/StudioListPage'
import { SourcesPage } from '@/features/sources/SourcesPage'
import { AnalyticsPage } from '@/features/analytics/AnalyticsPage'
import { SchedulesPage } from '@/features/schedules/SchedulesPage'
import { ServersPage } from '@/features/servers/ServersPage'

const router = createBrowserRouter([
  { path: '/login', element: <LoginPage /> },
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
          { path: 'broadcasts', element: <BroadcastsPage /> },
          { path: 'broadcasts/:id', element: <BroadcastDetailPage /> },
          { path: 'studio', element: <StudioListPage /> },
              { path: 'studio/:id', element: <StudioEditor /> },
          { path: 'schedules', element: <SchedulesPage /> },
          { path: 'sources', element: <SourcesPage /> },
          { path: 'destinations', element: <DestinationsPage /> },
          { path: 'media', element: <MediaPage /> },
          { path: 'servers', element: <ServersPage /> },
          { path: 'analytics', element: <AnalyticsPage /> },
          { path: 'settings', element: <SettingsPage /> },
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
