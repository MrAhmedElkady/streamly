import { BarChart3, CalendarClock, Server } from 'lucide-react'
import { SectionPlaceholder } from './SectionPlaceholder'

export const SchedulesPage = () => (
  <SectionPlaceholder
    title="Schedules" icon={CalendarClock} plannedFor="phase 6"
    description="Start and stop broadcasts automatically, once or on a recurring calendar."
    detail="Scheduling builds on broadcasts. You'll get a calendar view, recurring rules and time zone–aware start times."
  />
)
export const ServersPage = () => (
  <SectionPlaceholder
    title="Servers" icon={Server} plannedFor="phase 6"
    description="Machines that run your broadcasts, with their load and health."
    detail="This server already runs broadcasts locally. Adding remote servers comes with the agent, which connects out to Streamly over an encrypted channel."
  />
)
export const AnalyticsPage = () => (
  <SectionPlaceholder
    title="Analytics" icon={BarChart3} plannedFor="phase 6"
    description="Streaming time, reliability per destination and server load over time."
    detail="Charts fill in from real broadcast history, so this page starts once broadcasts are recorded."
  />
)
