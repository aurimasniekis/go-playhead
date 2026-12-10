import * as React from 'react'
import { Link, createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { Cable } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Meta, SettingsList, SettingsPage, SettingsRow } from '@/features/settings/SettingsPage'
import { api } from '@/lib/api/client'
import { oauthGrantsQuery, qk } from '@/lib/api/queries'
import type { OAuthGrant } from '@/lib/api/types'
import { formatDate, relativeTime } from '@/lib/format'
import { usePlayHeadMutation } from '@/lib/mutation'

export const Route = createFileRoute('/_app/settings/apps')({ component: Apps })

const kindLabel: Record<OAuthGrant['client_kind'], string> = { dynamic: 'Unverified', metadata: 'Identified by address' }

function Apps() {
  const q = useQuery(oauthGrantsQuery)
  const [removing, setRemoving] = React.useState<OAuthGrant>()
  const disconnect = usePlayHeadMutation({
    mutationFn: (id: string) => api(`/oauth/grants/${encodeURIComponent(id)}`, { method: 'DELETE' }),
    invalidate: [qk.oauthGrants],
    success: 'App disconnected. It stopped working immediately.',
  })
  // The owner is only worth showing when the list holds more than one person's apps.
  const owners = new Set((q.data ?? []).map((g) => g.user_id))
  const showOwner = owners.size > 1
  return (
    <SettingsPage title="Connected apps" description="Apps you let into PlayHead by signing in, such as an MCP client. Each acts as you, limited to the permissions you approved.">
      {q.isPending && (
        <div className="flex flex-col gap-2" aria-busy="true">
          <Skeleton className="h-20 rounded-lg" />
          <Skeleton className="h-20 rounded-lg" />
        </div>
      )}
      {q.isError && <ErrorState title="Could not load connected apps" error={q.error} onRetry={() => void q.refetch()} />}
      {q.data && q.data.length === 0 && (
        <div className="rounded-lg border border-dashed border-default">
          <EmptyState
            icon={Cable}
            title="No connected apps."
            description="Apps appear here after an MCP client connects by signing in. Give the client your MCP address and approve it in the browser."
            action={
              <Button asChild variant="primary">
                <Link to="/mcp">How to connect an app</Link>
              </Button>
            }
          />
        </div>
      )}
      {q.data && q.data.length > 0 && (
        <SettingsList label="Connected apps">
          {q.data.map((g) => (
            <SettingsRow key={g.id}>
              <div className="flex min-w-0 flex-1 items-start gap-3">
                <span className="mt-0.5 flex size-9 shrink-0 items-center justify-center rounded-md bg-elevated text-secondary">
                  <Cable className="size-4" strokeWidth={1.75} aria-hidden="true" />
                </span>
                <div className="min-w-0 flex-1">
                  <p className="flex flex-wrap items-center gap-2 text-item text-primary">
                    <span className="min-w-0 break-words">{g.client_name}</span>
                    <Badge tone={g.client_kind === 'dynamic' ? 'time' : 'neutral'}>{kindLabel[g.client_kind]}</Badge>
                  </p>
                  {g.client_uri && <p className="mt-0.5 font-mono text-micro break-all text-muted">{g.client_uri}</p>}
                  <Meta
                    items={[
                      showOwner && `Owner ${g.username}`,
                      `Connected ${formatDate(g.created_at)}`,
                      g.last_used_at ? `Used ${relativeTime(g.last_used_at)}` : 'Never used',
                      `Must be approved again on ${formatDate(g.expires_at)}`,
                    ]}
                  />
                  <div className="mt-2 flex flex-wrap gap-1">
                    {g.scopes.map((s) => (
                      <Badge key={s} className="font-mono">
                        {s}
                      </Badge>
                    ))}
                  </div>
                </div>
              </div>
              <Button size="sm" variant="danger" onClick={() => setRemoving(g)} aria-label={`Disconnect ${g.client_name}`} className="self-start sm:self-center">
                Disconnect
              </Button>
            </SettingsRow>
          ))}
        </SettingsList>
      )}
      <ConfirmDialog
        open={!!removing}
        onOpenChange={(o) => !o && setRemoving(undefined)}
        title={`Disconnect “${removing?.client_name ?? ''}”?`}
        description="The app stops working immediately. To use it again, it has to be connected and approved from the start."
        confirmLabel="Disconnect"
        tone="danger"
        onConfirm={() => (removing ? disconnect.mutateAsync(removing.id) : undefined)}
      />
    </SettingsPage>
  )
}
