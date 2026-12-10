import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { CircleCheck, FileUp, TriangleExclamationPoint, Trash2, X } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Meta, SettingsList, SettingsPage, SettingsRow, SettingsSection } from '@/features/settings/SettingsPage'
import { announce } from '@/lib/announce'
import { api, errorMessage, upload } from '@/lib/api/client'
import { importActive, importsQuery, qk } from '@/lib/api/queries'
import type { ImportBatch } from '@/lib/api/types'
import { formatDate, formatDateTime } from '@/lib/format'
import { formatBytes, IMPORT_EXTENSIONS, importPercent, importSummary, uploadProblem } from '@/lib/imports'
import { usePlayHeadMutation } from '@/lib/mutation'
import { can, useSession } from '@/lib/session'
import { cn } from '@/lib/utils'
import { useQueryClient } from '@tanstack/react-query'

const STATUS: Record<ImportBatch['status'], { label: string; tone: 'neutral' | 'accent' | 'location' | 'urgent' }> = {
  queued: { label: 'Queued', tone: 'neutral' },
  running: { label: 'Importing', tone: 'accent' },
  done: { label: 'Done', tone: 'location' },
  failed: { label: 'Failed', tone: 'urgent' },
  cancelled: { label: 'Cancelled', tone: 'neutral' },
}

export function ImportPage() {
  const { data: session } = useSession()
  const canRead = can(session, 'history.read')
  const canWrite = can(session, 'history.write')
  const q = useQuery({ ...importsQuery, enabled: canRead })
  return (
    <SettingsPage title="Import" description="Add the listening history Spotify keeps for your account, so statistics reach back before PlayHead started recording.">
      <Instructions />
      {canRead && canWrite && <Uploader />}
      {canRead && !canWrite && <p className="text-[13px] leading-5 text-muted">Uploading, cancelling and deleting imports needs the history.write permission.</p>}
      {!canRead ? (
        <EmptyState icon={FileUp} title="You cannot see the imports" description="Your account lacks the history.read permission." />
      ) : (
        <SettingsSection title="Imports" bare>
          {q.isPending && (
            <div className="flex flex-col gap-2" aria-busy="true">
              <Skeleton className="h-20 rounded-lg" />
              <Skeleton className="h-20 rounded-lg" />
            </div>
          )}
          {q.isError && <ErrorState title="Could not load the imports" error={q.error} onRetry={() => void q.refetch()} />}
          {q.data && q.data.length === 0 && <EmptyState icon={FileUp} title="Nothing has been imported yet" description="Upload your export above. It is read in the background and appears here." className="rounded-lg border border-subtle bg-surface" />}
          {q.data && q.data.length > 0 && (
            <SettingsList label="Imports">
              {q.data.map((b) => (
                <ImportRow key={b.id} b={b} canWrite={canWrite} />
              ))}
            </SettingsList>
          )}
        </SettingsSection>
      )}
    </SettingsPage>
  )
}

function Instructions() {
  return (
    <SettingsSection title="How to get your history">
      <div className="flex flex-col gap-3 text-[13px] leading-5 text-secondary">
        <ol className="list-decimal space-y-1 pl-5">
          <li>
            On Spotify&apos;s website, open <span className="text-primary">Account</span>, then <span className="text-primary">Privacy settings</span>.
          </li>
          <li>
            Under <span className="text-primary">Download your data</span>, tick <span className="text-primary">Extended streaming history</span> and request it. Spotify can take up to 30 days to send it.
          </li>
          <li>Download the zip file from Spotify&apos;s email and upload it below as it is. There is no need to unpack it.</li>
        </ol>
        <ul className="list-disc space-y-1 pl-5 text-muted">
          <li>Plays PlayHead already recorded are matched with the export, not added a second time.</li>
          <li>Plays from private sessions are skipped.</li>
          <li>IP addresses in the export are never stored.</li>
          <li>Uploading the same file again is refused.</li>
        </ul>
      </div>
    </SettingsSection>
  )
}

interface Sending {
  name: string
  index: number
  total: number
  /** 0..1 of the current file. */
  progress: number
}

function Uploader() {
  const qc = useQueryClient()
  const input = React.useRef<HTMLInputElement>(null)
  const [over, setOver] = React.useState(false)
  const [sending, setSending] = React.useState<Sending>()
  const [problems, setProblems] = React.useState<{ name: string; message: string }[]>([])
  const busy = !!sending

  const send = async (files: File[]) => {
    if (files.length === 0 || busy) return
    const found: { name: string; message: string }[] = []
    let ok = 0
    for (const [index, file] of files.entries()) {
      const problem = uploadProblem(file)
      if (problem) {
        found.push({ name: file.name, message: problem })
        continue
      }
      setSending({ name: file.name, index, total: files.length, progress: 0 })
      try {
        await upload<ImportBatch>('/imports', file, { query: { filename: file.name }, onProgress: (progress) => setSending({ name: file.name, index, total: files.length, progress }) })
        ok++
      } catch (e) {
        found.push({ name: file.name, message: errorMessage(e) })
      }
    }
    setSending(undefined)
    setProblems(found)
    if (ok > 0) {
      announce(ok === 1 ? 'Upload finished. The import has started.' : `${ok} uploads finished. The imports have started.`, 'success')
      void qc.invalidateQueries({ queryKey: qk.imports })
    }
  }

  const pick = () => input.current?.click()
  const pct = sending ? Math.round(sending.progress * 100) : 0
  return (
    <SettingsSection title="Upload">
      <div className="flex flex-col gap-3">
        <div
          role="group"
          aria-label="Upload area"
          onDragEnter={(e) => {
            e.preventDefault()
            setOver(true)
          }}
          onDragOver={(e) => {
            e.preventDefault()
            e.dataTransfer.dropEffect = 'copy'
            setOver(true)
          }}
          onDragLeave={(e) => {
            if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false)
          }}
          onDrop={(e) => {
            e.preventDefault()
            setOver(false)
            void send([...e.dataTransfer.files])
          }}
          className={cn(
            'flex flex-col items-center gap-3 rounded-lg border-2 border-dashed px-4 py-8 text-center transition-colors duration-150 ease-playhead',
            over ? 'border-accent bg-accent-soft' : 'border-default bg-canvas',
          )}
        >
          <FileUp className="size-6 text-muted" strokeWidth={1.75} aria-hidden="true" />
          <div className="text-[13px] leading-5">
            <p className="font-medium text-primary">{over ? 'Drop to upload' : 'Drop your export here'}</p>
            <p className="text-muted">{IMPORT_EXTENSIONS.join(' or ')} files from Spotify</p>
          </div>
          <input
            ref={input}
            type="file"
            multiple
            accept=".zip,.json,application/zip,application/json"
            tabIndex={-1}
            aria-hidden="true"
            className="sr-only"
            onChange={(e) => {
              const files = [...(e.target.files ?? [])]
              e.target.value = ''
              void send(files)
            }}
          />
          <Button variant="primary" onClick={pick} disabled={busy}>
            <FileUp aria-hidden="true" /> Choose a file
          </Button>
        </div>

        {sending && (
          <div role="status" className="flex flex-col gap-1.5">
            <p className="flex justify-between gap-3 text-[13px] leading-5">
              <span className="min-w-0 truncate text-primary">
                Uploading {sending.name}
                {sending.total > 1 ? ` (${sending.index + 1} of ${sending.total})` : ''}
              </span>
              <span className="shrink-0 text-muted tabular">{pct}%</span>
            </p>
            <div role="progressbar" aria-label="Upload progress" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} className="h-1.5 overflow-hidden rounded-full bg-surface-hover">
              <div className="h-full rounded-full bg-accent transition-[width] duration-150 ease-playhead" style={{ width: `${pct}%` }} />
            </div>
          </div>
        )}

        {problems.length > 0 && (
          <div role="alert" className="flex items-start gap-3 rounded-lg border border-urgent/25 bg-urgent-soft p-3.5">
            <TriangleExclamationPoint className="mt-0.5 size-4 shrink-0 text-urgent-fg" strokeWidth={1.75} aria-hidden="true" />
            <ul className="min-w-0 flex-1 space-y-1 text-[13px] leading-5">
              {problems.map((p, i) => (
                <li key={i}>
                  <span className="font-medium text-primary break-words">{p.name}</span>
                  <span className="text-secondary"> was not uploaded. {p.message}</span>
                </li>
              ))}
            </ul>
            <Button size="icon-sm" variant="ghost" onClick={() => setProblems([])} aria-label="Dismiss" className="-mt-1 -mr-1 shrink-0">
              <X aria-hidden="true" />
            </Button>
          </div>
        )}
      </div>
    </SettingsSection>
  )
}

function ImportRow({ b, canWrite }: { b: ImportBatch; canWrite: boolean }) {
  const [confirm, setConfirm] = React.useState(false)
  const st = STATUS[b.status]
  const active = importActive(b)
  const cancel = usePlayHeadMutation({
    mutationFn: () => api(`/imports/${encodeURIComponent(b.id)}/cancel`, { method: 'POST' }),
    invalidate: [qk.imports],
    success: 'Import cancelled. Plays it already added stay.',
  })
  const remove = usePlayHeadMutation({
    mutationFn: () => api(`/imports/${encodeURIComponent(b.id)}`, { method: 'DELETE' }),
    reauth: true,
    invalidate: [qk.imports, qk.plays, qk.stats],
    success: 'Import deleted.',
  })
  const pct = importPercent(b)
  const range = b.first_at && b.last_at ? `${formatDate(b.first_at)} to ${formatDate(b.last_at)}` : undefined
  const summary = b.status === 'done' ? importSummary(b) : (b.status === 'cancelled' || b.status === 'failed') && b.rows_done > 0 ? `Before it stopped: ${importSummary(b)}` : undefined
  return (
    <SettingsRow className="sm:items-start">
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
          <p className="min-w-0 break-all text-[14px] leading-5 font-medium text-primary">{b.filename}</p>
          <Badge tone={st.tone}>{st.label}</Badge>
        </div>
        <Meta items={[formatBytes(b.size_bytes), `uploaded ${formatDateTime(b.created_at)}`, range && `plays from ${range}`]} />
        {active && (
          <div className="mt-2.5">
            {pct === undefined ? (
              <p role="status" className="text-meta font-normal text-muted">
                {b.status === 'queued' ? 'Waiting to start' : 'Reading the file'}
              </p>
            ) : (
              <>
                <div role="progressbar" aria-label={`Import progress for ${b.filename}`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} className="h-1.5 overflow-hidden rounded-full bg-surface-hover">
                  <div className="h-full rounded-full bg-accent transition-[width] duration-300 ease-playhead" style={{ width: `${pct}%` }} />
                </div>
                <p className="mt-1 text-meta font-normal text-muted tabular">
                  {pct}% · {b.rows_done.toLocaleString('en-GB')} of {b.rows_total.toLocaleString('en-GB')} rows
                </p>
              </>
            )}
          </div>
        )}
        {summary && (
          <p className="mt-2 flex items-start gap-1.5 text-[13px] leading-5 text-secondary">
            {b.status === 'done' && <CircleCheck className="mt-0.5 size-4 shrink-0 text-location-fg" strokeWidth={1.75} aria-hidden="true" />}
            <span>{summary}.</span>
          </p>
        )}
        {b.error && (
          <p role="status" className="mt-2 text-[13px] leading-5 break-words text-urgent-fg">
            {b.error}
          </p>
        )}
      </div>
      {canWrite && (
        <div className="flex shrink-0 items-center gap-2">
          {active && (
            <Button onClick={() => cancel.mutate()} disabled={cancel.isPending}>
              Cancel import
            </Button>
          )}
          <Button variant="danger" onClick={() => setConfirm(true)}>
            <Trash2 aria-hidden="true" /> Delete
          </Button>
        </div>
      )}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        title="Delete this import?"
        description={`This removes the plays that came only from ${b.filename}. Plays PlayHead also recorded itself are kept. It needs a recent sign-in.`}
        confirmLabel="Delete import"
        tone="danger"
        onConfirm={() => remove.mutateAsync()}
      />
    </SettingsRow>
  )
}
