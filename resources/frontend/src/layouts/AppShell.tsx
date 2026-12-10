import { Outlet } from 'react-router'
import { useRefetchOnReconnect } from '@/hooks/use-realtime'
import { BottomNav } from './BottomNav'
import { Sidebar } from './Sidebar'
import { TallyStrip, Topbar } from './Topbar'

export function AppShell() {
  useRefetchOnReconnect()
  return (
    <div className="flex h-dvh flex-col pt-[env(safe-area-inset-top)]">
      <TallyStrip />
      <div className="flex min-h-0 flex-1">
        <Sidebar />
        <div className="flex min-w-0 flex-1 flex-col">
          <Topbar />
          <main id="main" className="min-h-0 flex-1 overflow-y-auto overscroll-contain">
            <Outlet />
          </main>
          <BottomNav />
        </div>
      </div>
    </div>
  )
}
