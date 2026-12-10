import * as React from 'react'
import { useNavigate } from '@tanstack/react-router'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input, Textarea } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { api, ApiError, errorMessage } from '@/lib/api/client'
import { qk } from '@/lib/api/queries'
import type { PlaylistHit } from '@/lib/api/types'
import { usePlayHeadMutation } from '@/lib/mutation'
import { commandError } from '@/lib/spotify'

/** NewPlaylistDialog creates an empty playlist (private unless switched) and opens it. */
export function NewPlaylistDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const navigate = useNavigate()
  const [name, setName] = React.useState('')
  const [description, setDescription] = React.useState('')
  const [isPublic, setPublic] = React.useState(false)
  const [touched, setTouched] = React.useState(false)
  const [serverErr, setServerErr] = React.useState<Record<string, string>>({})
  const publicId = React.useId()

  const create = usePlayHeadMutation({
    mutationFn: (body: { name: string; description?: string; public: boolean }) => api<PlaylistHit>('/playlists', { method: 'POST', body }),
    silentErrors: true,
    invalidate: [qk.playlists],
    success: (p) => `Playlist “${p.name}” created.`,
    onSuccess: (p) => {
      onOpenChange(false)
      setName('')
      setDescription('')
      setPublic(false)
      setTouched(false)
      void navigate({ to: '/playlists/$id', params: { id: p.id } })
    },
  })
  const nameError = touched && !name.trim() ? 'Enter a name for the playlist' : undefined
  const submit = async () => {
    setTouched(true)
    setServerErr({})
    if (!name.trim()) return
    try {
      await create.mutateAsync({ name: name.trim(), ...(description.trim() ? { description: description.trim() } : {}), public: isPublic })
    } catch (e) {
      setServerErr(e instanceof ApiError ? { ...e.fieldErrors(), _: commandError(e) } : { _: errorMessage(e) })
    }
  }
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="New playlist" description="The playlist is created in your Spotify account.">
        <form
          onSubmit={(e) => {
            e.preventDefault()
            void submit()
          }}
          className="flex flex-col gap-4"
        >
          <Field label="Name" required error={nameError ?? serverErr.name}>
            {(p) => <Input {...p} autoFocus maxLength={100} value={name} onChange={(e) => setName(e.target.value)} onBlur={() => setTouched(true)} placeholder="Road trip" />}
          </Field>
          <Field label="Description" error={serverErr.description}>
            {(p) => <Textarea {...p} minRows={2} maxRows={5} maxLength={300} value={description} onChange={(e) => setDescription(e.target.value)} />}
          </Field>
          <div className="flex items-center justify-between gap-4 rounded-md border border-subtle p-3">
            <Label htmlFor={publicId} className="min-w-0 text-[13px] leading-5">
              Public playlist
              <span className="block font-normal text-muted">Anyone with the link can see it on Spotify.</span>
            </Label>
            <Switch id={publicId} checked={isPublic} onCheckedChange={setPublic} />
          </div>
          {serverErr._ && (
            <p role="alert" className="text-[13px] text-urgent-fg">
              {serverErr._}
            </p>
          )}
          <DialogFooter className="mt-1">
            <Button onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" variant="primary" disabled={create.isPending}>
              {create.isPending ? 'Creating…' : 'Create playlist'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
