import { useMutation, useQueryClient, type QueryKey } from '@tanstack/react-query'
import { announce } from './announce'
import { errorMessage } from './api/client'
import { withReauth } from '@/features/auth/reauth'

interface Opts<V, D> {
  mutationFn: (vars: V) => Promise<D>
  /** Identifies the mutation for useIsMutating. */
  mutationKey?: QueryKey
  /** Query key prefixes invalidated after success (see qk in lib/api/queries.ts). */
  invalidate?: QueryKey[]
  /** Announced on success; never shown before the server confirmed. */
  success?: string | ((data: D, vars: V) => string)
  /** Retry once after re-authentication when the server requires it. */
  reauth?: boolean
  /** Errors are announced unless the caller shows them inline. */
  silentErrors?: boolean
  /** Replaces the default error text (e.g. to add a hint for a known error code). */
  errorMessage?: (e: unknown) => string
  onSuccess?: (data: D, vars: V) => void
}

/** usePlayHeadMutation wraps useMutation with save announcements, re-auth and cache invalidation. */
export function usePlayHeadMutation<V = void, D = unknown>(o: Opts<V, D>) {
  const qc = useQueryClient()
  return useMutation<D, Error, V>({
    mutationKey: o.mutationKey,
    mutationFn: (v) => (o.reauth ? withReauth(() => o.mutationFn(v)) : o.mutationFn(v)),
    onSuccess: async (data, vars) => {
      await Promise.all((o.invalidate ?? []).map((k) => qc.invalidateQueries({ queryKey: k })))
      if (o.success) announce(typeof o.success === 'function' ? o.success(data, vars) : o.success, 'success')
      o.onSuccess?.(data, vars)
    },
    onError: (e) => {
      if (!o.silentErrors) announce(o.errorMessage ? o.errorMessage(e) : errorMessage(e), 'error')
    },
  })
}
