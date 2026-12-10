import { useQuery, useQueryClient } from '@tanstack/react-query'
import { getRouteApi, useNavigate } from '@tanstack/react-router'
import { Check, TriangleExclamationPoint } from 'lucide-react'
import * as React from 'react'
import { Logo } from '@/components/brand/Logo'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { ErrorState, Skeleton, Spinner } from '@/components/ui/feedback'
import { api, ApiError } from '@/lib/api/client'
import { oauthRequestQuery } from '@/lib/api/queries'
import type { OAuthRequest } from '@/lib/api/types'
import { canApprove, consentPath, defaultScopes, toggleScope } from '@/lib/oauth'
import { useSession } from '@/lib/session'

const route = getRouteApi('/oauth/consent')

/** Every piece of client-supplied text below is rendered as plain text: never as HTML, never as a link. */
export function OAuthConsentPage() {
  const { req } = route.useSearch()
  React.useEffect(() => {
    document.title = 'Connect an app · PlayHead'
  }, [])
  return (
    <main id="main" className="relative flex min-h-dvh flex-col items-center px-4 pt-[max(8vh,calc(env(safe-area-inset-top)+32px))] pb-[max(32px,env(safe-area-inset-bottom))]">
      <div className="w-full max-w-[460px]">
        <div className="mb-6 flex justify-center">
          <Logo variant="mark" size={40} title="PlayHead" />
        </div>
        <div className="rounded-xl border border-subtle bg-surface p-5 shadow-card sm:p-6">{req ? <Request req={req} /> : <Notice title="This link is incomplete" text="There is no request to answer. Go back to the app and start again." />}</div>
      </div>
    </main>
  )
}

function Notice({ title, text }: { title: string; text: string }) {
  return (
    <div role="alert" className="flex flex-col items-center px-2 py-6 text-center">
      <div className="mb-4 flex size-11 items-center justify-center rounded-xl border border-subtle bg-elevated text-muted">
        <TriangleExclamationPoint className="size-5" strokeWidth={1.75} aria-hidden="true" />
      </div>
      <h1 className="text-item text-primary">{title}</h1>
      <p className="mt-1.5 text-[13px] leading-5 text-muted">{text}</p>
    </div>
  )
}

function Request({ req }: { req: string }) {
  const q = useQuery(oauthRequestQuery(req))
  if (q.isPending) {
    return (
      <div aria-busy="true" className="flex flex-col gap-3">
        <span className="sr-only">Loading the request</span>
        <Skeleton className="h-7 w-3/4" />
        <Skeleton className="h-20" />
        <Skeleton className="h-32" />
      </div>
    )
  }
  if (q.error instanceof ApiError && q.error.status === 404) {
    return <Notice title="Request not found" text="This request has expired or was already answered. Go back to the app and start again." />
  }
  if (q.isError) return <ErrorState title="Could not load the request" error={q.error} onRetry={() => void q.refetch()} className="py-6" />
  return <Consent req={req} data={q.data} />
}

function Consent({ req, data }: { req: string; data: OAuthRequest }) {
  const { data: session } = useSession()
  const qc = useQueryClient()
  const navigate = useNavigate()
  const [selected, setSelected] = React.useState(() => defaultScopes(data.scopes))
  const [busy, setBusy] = React.useState<'allow' | 'refuse'>()
  const [error, setError] = React.useState<string>()
  const [redirecting, setRedirecting] = React.useState(false)

  const decide = async (approve: boolean) => {
    if (busy) return
    setBusy(approve ? 'allow' : 'refuse')
    setError(undefined)
    try {
      const r = await api<{ redirect_to: string }>('/oauth/request/decision', { method: 'POST', body: approve ? { req, approve, scopes: selected } : { req, approve } })
      setRedirecting(true)
      window.location.assign(r.redirect_to)
    } catch (e) {
      setError(e instanceof ApiError ? e.message : 'Could not send your answer. Try again.')
      setBusy(undefined)
    }
  }

  const otherAccount = async () => {
    try {
      await api('/auth/sign-out', { method: 'POST' })
    } catch {
      // Carry on to the sign-in page either way.
    }
    qc.clear()
    void navigate({ to: '/sign-in', search: { error: undefined, next: consentPath(req) } })
  }

  if (redirecting) {
    return (
      <div role="status" className="flex flex-col items-center gap-2 px-2 py-8 text-center">
        <Spinner size={22} label="Returning to the app" />
        <p className="text-item text-primary">Returning to the app…</p>
        <p className="text-[13px] leading-5 text-muted">You can close this page.</p>
      </div>
    )
  }

  const kind =
    data.client_kind === 'dynamic' ? (
      <>It registered itself just now and has not been verified.</>
    ) : (
      <>
        It is identified by the address <code className="font-mono break-all text-secondary">{data.client_id}</code>.
      </>
    )

  return (
    <div className="flex flex-col gap-5">
      <div>
        <h1 className="text-title break-words text-primary">Connect {data.client_name} to PlayHead?</h1>
        {session?.user && (
          <p className="mt-1.5 text-[13px] leading-5 text-muted">
            Signed in as <span className="font-medium text-secondary">{session.user.username}</span>.{' '}
            <button type="button" onClick={() => void otherAccount()} className="rounded-xs text-accent-fg underline-offset-4 hover:underline pointer-coarse:py-2">
              Not you? Sign in as someone else
            </button>
          </p>
        )}
      </div>

      <div className="rounded-md border border-time/25 bg-time-soft px-3 py-2.5 text-[13px] leading-5 text-time-fg">
        <p className="font-medium">PlayHead has not verified this app.</p>
        <p className="mt-0.5">The name above is what the app says about itself. Only continue if you started this connection yourself.</p>
      </div>

      <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-1.5 text-[13px] leading-5">
        <dt className="text-muted">Name</dt>
        <dd className="min-w-0 break-words text-primary">{data.client_name}</dd>
        <dt className="text-muted">Identity</dt>
        <dd className="min-w-0 text-secondary">{kind}</dd>
        {data.client_uri && (
          <>
            <dt className="text-muted">Website</dt>
            <dd className="min-w-0 font-mono break-all text-secondary">{data.client_uri}</dd>
          </>
        )}
        <dt className="text-muted">Answer goes to</dt>
        <dd className="min-w-0 font-mono break-all text-secondary">{data.redirect_host}</dd>
      </dl>

      <fieldset className="flex flex-col gap-2">
        <legend className="mb-1 text-meta text-secondary">It will be able to</legend>
        <div className="divide-y divide-subtle rounded-md border border-subtle">
          {data.scopes.map((s) => {
            const id = `scope-${s.scope}`
            return (
              <div key={s.scope} className="flex items-start gap-3 px-3 py-2.5">
                <Checkbox
                  id={id}
                  className="mt-0.5"
                  disabled={!s.available || !!busy}
                  checked={selected.includes(s.scope)}
                  onCheckedChange={(v) => setSelected((cur) => toggleScope(cur, s.scope, v === true, data.scopes))}
                />
                <label htmlFor={id} className="min-w-0 text-[13px] leading-5">
                  <code className="font-mono text-primary">{s.scope}</code>
                  <span className="block text-muted">{s.description}</span>
                  {!s.available && <span className="block text-urgent-fg">Your account does not have this permission.</span>}
                </label>
              </div>
            )
          })}
        </div>
        {selected.length === 0 && <p className="text-meta font-normal text-muted">Choose at least one permission to allow.</p>}
      </fieldset>

      {error && (
        <p role="alert" className="rounded-md border border-urgent/25 bg-urgent-soft px-3 py-2.5 text-[13px] leading-5 text-urgent-fg">
          {error}
        </p>
      )}

      <div className="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
        <Button size="lg" onClick={() => void decide(false)} aria-disabled={!!busy || undefined}>
          {busy === 'refuse' ? 'Refusing…' : 'Refuse'}
        </Button>
        <Button variant="primary" size="lg" onClick={() => void decide(true)} aria-disabled={!!busy || !canApprove(selected, data.scopes) || undefined}>
          {busy === 'allow' ? <Spinner className="text-on-accent" label="Allowing" /> : <Check aria-hidden="true" />}
          {busy === 'allow' ? 'Allowing…' : 'Allow'}
        </Button>
      </div>
    </div>
  )
}
