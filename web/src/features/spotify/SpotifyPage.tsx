import * as React from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CircleCheck, ExternalLink, Pause, Play, TriangleExclamationPoint, X } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CopyButton } from '@/components/ui/code-block'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { Meta, SettingsPage, SettingsSection } from '@/features/settings/SettingsPage'
import { api } from '@/lib/api/client'
import { qk, spotifyQuery, trackerQuery } from '@/lib/api/queries'
import type { SpotifyConnection, TrackerStatus } from '@/lib/api/types'
import { formatDateTime, relativeTime } from '@/lib/format'
import { usePlayHeadMutation } from '@/lib/mutation'
import { can, useSession } from '@/lib/session'
import { callbackNotice, expiryState, expiryText, type CallbackNotice } from '@/lib/spotify'
import { cn } from '@/lib/utils'

/** The browser navigates here (not fetch): the server redirects on to Spotify. */
const CONNECT_URL = '/api/v1/spotify/connect'

const STATUS: Record<SpotifyConnection['status'], { label: string; tone: 'neutral' | 'accent' | 'urgent' | 'time' }> = {
  not_configured: { label: 'Not configured', tone: 'neutral' },
  disconnected: { label: 'Not connected', tone: 'neutral' },
  connected: { label: 'Connected', tone: 'accent' },
  reauth_required: { label: 'Reconnect required', tone: 'urgent' },
}

export function SpotifyPage({ callback }: { callback: { connected?: boolean; error?: string } }) {
  const { data: session } = useSession()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [notice, setNotice] = React.useState<CallbackNotice>()

  // Show the outcome of the OAuth round trip once, then clean the address bar.
  const { connected, error } = callback
  React.useEffect(() => {
    const n = callbackNotice({ connected, error })
    if (!n) return
    setNotice(n)
    void qc.invalidateQueries({ queryKey: qk.spotify })
    void qc.invalidateQueries({ queryKey: qk.tracker })
    void navigate({ to: '/settings/spotify', search: {}, replace: true })
  }, [connected, error, qc, navigate])

  const q = useQuery(spotifyQuery)
  const canWrite = can(session, 'settings.write')
  return (
    <SettingsPage title="Spotify" description="The Spotify account PlayHead listens to. One account is tracked; plays are recorded while it is connected and tracking is on.">
      {notice && <Notice notice={notice} onDismiss={() => setNotice(undefined)} />}
      {q.isPending && (
        <div className="flex flex-col gap-2" aria-busy="true">
          <Skeleton className="h-40 rounded-lg" />
          <Skeleton className="h-28 rounded-lg" />
        </div>
      )}
      {q.isError && <ErrorState title="Could not load the Spotify connection" error={q.error} onRetry={() => void q.refetch()} />}
      {q.data && <ConnectionCard c={q.data} canWrite={canWrite} />}
      {q.data && q.data.status !== 'not_configured' && can(session, 'playback.read') && <TrackerCard canWrite={canWrite} />}
    </SettingsPage>
  )
}

function Notice({ notice, onDismiss }: { notice: CallbackNotice; onDismiss: () => void }) {
  const ok = notice.tone === 'success'
  const Icon = ok ? CircleCheck : TriangleExclamationPoint
  return (
    <div role={ok ? 'status' : 'alert'} className={cn('flex items-start gap-3 rounded-lg border p-3.5', ok ? 'border-location/25 bg-location-soft' : 'border-urgent/25 bg-urgent-soft')}>
      <Icon className={cn('mt-0.5 size-4 shrink-0', ok ? 'text-location-fg' : 'text-urgent-fg')} strokeWidth={1.75} aria-hidden="true" />
      <div className="min-w-0 flex-1 text-[13px] leading-5">
        <p className="font-medium text-primary">{notice.title}</p>
        {notice.detail && <p className="text-secondary">{notice.detail}</p>}
      </div>
      <Button size="icon-sm" variant="ghost" onClick={onDismiss} aria-label="Dismiss" className="-mt-1 -mr-1 shrink-0">
        <X aria-hidden="true" />
      </Button>
    </div>
  )
}

function Warning({ title, children }: { title: string; children: React.ReactNode }) {
  return (
    <div role="status" className="flex items-start gap-3 rounded-md border border-time/25 bg-time-soft p-3">
      <TriangleExclamationPoint className="mt-0.5 size-4 shrink-0 text-time-fg" strokeWidth={1.75} aria-hidden="true" />
      <div className="min-w-0 text-[13px] leading-5">
        <p className="font-medium text-primary">{title}</p>
        <div className="text-secondary">{children}</div>
      </div>
    </div>
  )
}

function Fact({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="text-meta text-muted">{label}</dt>
      <dd className="mt-0.5 text-[14px] break-words text-primary">{children}</dd>
    </div>
  )
}

function ConnectionCard({ c, canWrite }: { c: SpotifyConnection; canWrite: boolean }) {
  const [confirm, setConfirm] = React.useState(false)
  const disconnect = usePlayHeadMutation({
    mutationFn: () => api('/spotify', { method: 'DELETE' }),
    reauth: true,
    invalidate: [qk.spotify, qk.tracker, qk.playback],
    success: 'Spotify disconnected. Recorded plays are kept.',
  })
  const st = STATUS[c.status]
  const expiry = expiryState(c)
  const connected = c.status === 'connected' || c.status === 'reauth_required'
  const connectLabel = connected ? 'Reconnect Spotify' : 'Connect Spotify'
  return (
    <SettingsSection
      title="Connection"
      actions={
        <Badge tone={st.tone} data-testid="spotify-status">
          {st.label}
        </Badge>
      }
    >
      <div className="flex flex-col gap-4">
        {c.status === 'not_configured' && <NotConfigured redirectURI={c.redirect_uri} />}

        {c.status === 'disconnected' && <p className="text-[13px] leading-5 text-muted">No Spotify account is connected. Connect one and PlayHead starts recording what you play.</p>}

        {connected && (
          <dl className="grid gap-x-6 gap-y-3 sm:grid-cols-2">
            <Fact label="Account">
              {c.display_name || c.spotify_user_id || 'Unknown'}
              {c.display_name && c.spotify_user_id && <span className="block font-mono text-meta text-muted">{c.spotify_user_id}</span>}
            </Fact>
            <Fact label="Connected">{c.authorized_at ? formatDateTime(c.authorized_at) : '—'}</Fact>
            <Fact label="Authorisation ends">{c.expires_at ? formatDateTime(c.expires_at) : '—'}</Fact>
            <Fact label="Permissions granted">
              {c.scopes.length ? (
                <span className="mt-1 flex flex-wrap gap-1">
                  {c.scopes.map((s) => (
                    <Badge key={s} className="font-mono">
                      {s}
                    </Badge>
                  ))}
                </span>
              ) : (
                'None'
              )}
            </Fact>
          </dl>
        )}

        {connected && expiry.warn && (
          <Warning title={c.status === 'reauth_required' ? 'Spotify needs you to connect again' : expiry.expired ? 'The Spotify authorisation has expired' : 'The Spotify authorisation ends soon'}>
            <p>
              Spotify authorisations stop working 180 days after connecting. {c.status === 'reauth_required' ? 'PlayHead can no longer read your playback.' : expiryText(expiry)} Reconnect to start a new period.
            </p>
          </Warning>
        )}

        {connected && c.missing_scopes.length > 0 && (
          <Warning title="Some permissions were not granted">
            <p>
              PlayHead is missing: <span className="font-mono">{c.missing_scopes.join(', ')}</span>. Features that need them will not work until you reconnect and accept every permission.
            </p>
          </Warning>
        )}

        {c.last_error && c.status !== 'not_configured' && (
          <p role="status" className="text-[13px] leading-5 text-urgent-fg">
            Last error: {c.last_error}
          </p>
        )}

        {canWrite && c.status !== 'not_configured' && (
          <div className="flex flex-wrap items-center gap-2">
            <Button asChild variant="primary">
              {/* A full navigation: the server redirects to Spotify and back. */}
              <a href={CONNECT_URL}>
                <ExternalLink aria-hidden="true" /> {connectLabel}
              </a>
            </Button>
            {connected && (
              <Button variant="danger" onClick={() => setConfirm(true)}>
                Disconnect
              </Button>
            )}
          </div>
        )}
        {!canWrite && c.status !== 'not_configured' && <p className="text-meta font-normal text-muted">Connecting or disconnecting Spotify needs the settings.write permission.</p>}
      </div>
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title="Disconnect Spotify?"
        description="PlayHead forgets the saved authorisation and stops recording. Plays and statistics already recorded are kept. You can connect again at any time."
        confirmLabel="Disconnect"
        tone="danger"
        onConfirm={() => disconnect.mutateAsync()}
      />
    </SettingsSection>
  )
}

const valueBox =
  'no-scrollbar flex min-h-8 min-w-0 flex-1 items-center overflow-x-auto rounded-md border border-default bg-canvas px-3 font-mono text-[13px] whitespace-nowrap text-primary pointer-coarse:min-h-11'

function NotConfigured({ redirectURI }: { redirectURI: string }) {
  return (
    <div className="flex flex-col gap-3 text-[13px] leading-5 text-secondary">
      <p>
        The server has no Spotify app yet. Create an app in the Spotify developer dashboard, then set <code className="font-mono text-primary">spotify.client_id</code> in the configuration and give the server the client secret (environment variable or secret file). Restart PlayHead afterwards.
      </p>
      <div>
        <p id="spotify-redirect-label" className="mb-1.5 text-meta text-secondary">
          Redirect URI to register in the dashboard
        </p>
        <div className="flex items-stretch gap-2">
          {/* tabIndex: a scrollable region must be reachable by keyboard. */}
          {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex */}
          <code tabIndex={0} aria-labelledby="spotify-redirect-label" className={valueBox}>
            {redirectURI}
          </code>
          <CopyButton text={redirectURI} label="Copy URI" done="Redirect URI copied" />
        </div>
      </div>
    </div>
  )
}

function trackerState(t: TrackerStatus): { label: string; tone: 'neutral' | 'accent' | 'urgent' | 'time' } {
  if (t.paused) return { label: 'Paused', tone: 'time' }
  if (!t.enabled) return { label: 'Off', tone: 'neutral' }
  if (t.problem) return { label: 'Problem', tone: 'urgent' }
  return t.polling ? { label: 'Recording', tone: 'accent' } : { label: 'Waiting', tone: 'neutral' }
}

function TrackerCard({ canWrite }: { canWrite: boolean }) {
  const q = useQuery(trackerQuery)
  const pause = usePlayHeadMutation({
    mutationFn: () => api<TrackerStatus>('/tracker/pause', { method: 'POST' }),
    invalidate: [qk.tracker],
    success: 'Tracking paused. Nothing is recorded until you resume.',
  })
  const resume = usePlayHeadMutation({
    mutationFn: () => api<TrackerStatus>('/tracker/resume', { method: 'POST' }),
    invalidate: [qk.tracker],
    success: 'Tracking resumed.',
  })
  const t = q.data
  const state = t ? trackerState(t) : undefined
  return (
    <SettingsSection
      title="Tracking"
      description="PlayHead asks Spotify what is playing every few seconds and records each play."
      actions={state && <Badge tone={state.tone}>{state.label}</Badge>}
    >
      {q.isPending && <Skeleton className="h-20" />}
      {q.isError && <ErrorState title="Could not load the tracker" error={q.error} onRetry={() => void q.refetch()} className="py-6" />}
      {t && (
        <div className="flex flex-col gap-4">
          {t.problem && (
            <Warning title="Tracking has a problem">
              <p>{t.problem}</p>
            </Warning>
          )}
          <dl className="grid gap-x-6 gap-y-3 sm:grid-cols-2">
            <Fact label="Plays recorded">{t.plays_recorded.toLocaleString('en-GB')}</Fact>
            <Fact label="Last check">{t.last_poll_at ? relativeTime(t.last_poll_at) : 'Not yet'}</Fact>
            <Fact label="Last successful check">{t.last_ok_at ? relativeTime(t.last_ok_at) : 'Not yet'}</Fact>
            <Fact label="Failed checks in a row">{t.consecutive_errors}</Fact>
          </dl>
          {t.last_error && (
            <Meta items={[`Last error: ${t.last_error}`, t.last_error_at && relativeTime(t.last_error_at)]} />
          )}
          {canWrite && t.enabled && (
            <div>
              {t.paused ? (
                <Button onClick={() => resume.mutate()} disabled={resume.isPending}>
                  <Play aria-hidden="true" /> Resume tracking
                </Button>
              ) : (
                <Button onClick={() => pause.mutate()} disabled={pause.isPending}>
                  <Pause aria-hidden="true" /> Pause tracking
                </Button>
              )}
            </div>
          )}
        </div>
      )}
    </SettingsSection>
  )
}
