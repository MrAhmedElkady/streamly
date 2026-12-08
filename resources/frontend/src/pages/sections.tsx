import { BarChart3, CalendarClock, Clapperboard, FolderOpen, Radio, Send, Server, Waypoints } from 'lucide-react'
import { SectionPlaceholder } from './SectionPlaceholder'

export const BroadcastsPage = () => (
  <SectionPlaceholder
    title="Broadcasts" icon={Radio} plannedFor="phase 3"
    description="Create broadcasts, start and stop them, and follow their health live."
    detail="Once the FFmpeg engine is in place you'll create broadcasts here, pick a source and destinations, and watch bitrate, FPS and logs while they run."
  />
)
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
export const SourcesPage = () => (
  <SectionPlaceholder
    title="Sources" icon={Waypoints} plannedFor="phase 3"
    description="HLS playlists, RTMP inputs and media files you can broadcast from."
    detail="Sources will be checked with FFprobe when you add them, so you'll see resolution, frame rate and codecs before going live."
  />
)
export const DestinationsPage = () => (
  <SectionPlaceholder
    title="Destinations" icon={Send} plannedFor="phase 4"
    description="Where your broadcasts go: Telegram, YouTube or any RTMP server."
    detail="Stream keys are stored encrypted and are never shown again after you save them. One broadcast can go to several destinations at once."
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
