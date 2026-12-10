import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { MonitorSpeaker } from 'lucide-react'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { devicesQuery } from '@/lib/api/queries'
import { Label } from '@/components/ui/label'
import { usePlayerCommand } from './commands'

/**
 * DevicePicker moves playback to another Spotify Connect device. Restricted devices cannot be commanded and stay disabled.
 * `activeId` is PlayHead's id of the device in use; the list carries Spotify's ids, so the selected entry is the one the
 * list marks active, and the list is read again when the device in use changes.
 */
export function DevicePicker({ activeId }: { activeId?: string | undefined }) {
  const q = useQuery(devicesQuery)
  const transfer = usePlayerCommand<string>({ request: (id) => ({ path: '/playback/transfer', body: { device_id: id, play: true } }) })
  const devices = q.data ?? []
  const { refetch } = q
  useEffect(() => {
    void refetch()
  }, [activeId, refetch])
  return (
    <div className="flex min-w-0 flex-col gap-1.5">
      <Label htmlFor="device-picker">
        <span className="inline-flex items-center gap-1.5">
          <MonitorSpeaker className="size-3.5" strokeWidth={1.75} aria-hidden="true" /> Device
        </span>
      </Label>
      <Select
        value={devices.find((d) => d.active)?.id ?? ''}
        onValueChange={(id) => transfer.mutate(id)}
        onOpenChange={(o) => o && void q.refetch()}
        disabled={q.isPending || transfer.isPending}
      >
        <SelectTrigger id="device-picker" aria-describedby={q.isError ? 'device-picker-err' : undefined}>
          <SelectValue placeholder={q.isPending ? 'Looking for devices' : devices.length ? 'Choose a device' : 'No devices found'} />
        </SelectTrigger>
        <SelectContent>
          {devices.map((d) => (
            <SelectItem key={d.id} value={d.id} disabled={d.restricted}>
              {d.name} <span className="text-muted">· {d.type.toLowerCase()}{d.restricted ? ', restricted' : ''}</span>
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
      {q.isError && (
        <p id="device-picker-err" className="text-meta font-normal text-urgent-fg">
          Could not load devices. {q.error.message}
        </p>
      )}
      {q.data && devices.length === 0 && <p className="text-meta font-normal text-muted">A device appears here while its Spotify app is open.</p>}
    </div>
  )
}
