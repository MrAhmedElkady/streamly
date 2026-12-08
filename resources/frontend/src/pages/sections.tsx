import { BarChart3, CalendarClock, Clapperboard, FolderOpen, Server } from 'lucide-react'
import { SectionPlaceholder } from './SectionPlaceholder'

export const StudioPage = () => (
  <SectionPlaceholder
    title="Studio" icon={Clapperboard} plannedFor="phase 5"
    description="Design logos, lower thirds, tickers and clocks that sit on top of your video."
    detail="The overlay editor needs the media library and the overlay compiler. Both come after broadcasting and destinations work end to end."
  />
)
export const SchedulesPage = () => (
  <SectionPlaceholder
    title="Schedules" icon={CalendarClock} plannedFor="phase 6"
    description="Start and stop broadcasts automatically, once or on a recurring calendar."
    detail="Scheduling builds on broadcasts. You'll get a calendar view, recurring rules and time zone–aware start times."
  />
)
export const MediaPage = () => (
  <SectionPlaceholder
    title="Media" icon={FolderOpen} plannedFor="phase 5"
    description="Images, logos and video files for overlays and file-based broadcasts."
    detail="Uploads are checked by content type, get thumbnails, and can be organized into folders."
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
