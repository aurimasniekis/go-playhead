import { createFileRoute } from '@tanstack/react-router'
import { OAuthConsentPage } from '@/features/oauth/ConsentPage'
import { consentPath } from '@/lib/oauth'
import { requireSession } from '@/lib/session'

/**
 * The consent page of the OAuth authorisation flow. It is a standalone screen (no app shell) but needs a
 * complete session: without one the user signs in first and comes back here, query string included.
 */
export const Route = createFileRoute('/oauth/consent')({
  validateSearch: (s: Record<string, unknown>): { req?: string } => ({ req: typeof s.req === 'string' && s.req ? s.req : undefined }),
  beforeLoad: async ({ context, search }) => {
    await requireSession(context.queryClient, search.req ? consentPath(search.req) : '/oauth/consent')
  },
  component: OAuthConsentPage,
})
