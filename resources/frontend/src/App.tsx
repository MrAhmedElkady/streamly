import { createBrowserRouter, RouterProvider } from 'react-router'
import { LoginPage } from '@/features/auth/LoginPage'
import { RequireAuth } from '@/features/auth/RequireAuth'
import { SettingsPage } from '@/features/settings/SettingsPage'
import { useApplyPreferences } from '@/hooks/use-apply-preferences'
import { AppShell } from '@/layouts/AppShell'
import { NotFoundPage } from '@/pages/NotFoundPage'
import { OverviewPage } from '@/pages/OverviewPage'
import {
  AnalyticsPage, BroadcastsPage, DestinationsPage, MediaPage, SchedulesPage, ServersPage, SourcesPage, StudioPage,
} from '@/pages/sections'

const router = createBrowserRouter([
  { path: '/login', element: <LoginPage /> },
  {
    element: <RequireAuth />,
    children: [
      {
        element: <AppShell />,
        children: [
          { index: true, element: <OverviewPage /> },
          { path: 'broadcasts', element: <BroadcastsPage /> },
          { path: 'studio', element: <StudioPage /> },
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
])

export default function App() {
  useApplyPreferences()
  return <RouterProvider router={router} />
}
