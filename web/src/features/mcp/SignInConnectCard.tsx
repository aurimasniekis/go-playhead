import { Link } from '@tanstack/react-router'
import { ChevronRight } from 'lucide-react'
import { CopyButton } from '@/components/ui/code-block'
import { SettingsSection } from '@/features/settings/SettingsPage'
import { mcpUrl } from './snippets'

const valueBox =
  'no-scrollbar flex min-h-8 min-w-0 flex-1 items-center overflow-x-auto rounded-md border border-default bg-canvas px-3 font-mono text-[13px] whitespace-nowrap text-primary pointer-coarse:min-h-11'

/** SignInConnectCard: connect by signing in (OAuth); the client only needs the MCP address. */
export function SignInConnectCard({ origin }: { origin: string }) {
  const url = mcpUrl(origin)
  return (
    <SettingsSection
      title="Connect by signing in"
      description="Clients such as Claude and Cursor can connect without a token: you give them the address below and approve the connection in your browser."
      actions={
        <Link to="/settings/apps" className="inline-flex h-8 items-center gap-0.5 rounded-md text-[13px] text-accent-fg hover:underline pointer-coarse:h-11">
          Connected apps <ChevronRight className="size-4" strokeWidth={1.75} aria-hidden="true" />
        </Link>
      }
    >
      <div className="flex flex-col gap-4">
        <ol className="list-decimal space-y-1 pl-5 text-[13px] leading-5 text-secondary">
          <li>Add a remote MCP server in your client and paste the address below. Nothing else is needed.</li>
          <li>The client opens PlayHead in your browser. Sign in if asked.</li>
          <li>Check the permissions the app asks for, then choose Allow.</li>
        </ol>
        <div className="flex items-stretch gap-2">
          {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex */}
          <code tabIndex={0} aria-label="MCP address for sign-in" className={valueBox}>
            {url}
          </code>
          <CopyButton text={url} label="Copy address" done="Address copied" />
        </div>
        <p className="text-[13px] leading-5 text-muted">
          An app that connects this way is unverified: the name it shows is its own claim. You can disconnect it at any time under Connected apps. A hosted client, for example claude.ai, reaches PlayHead from the internet, so
          sign-in from it only works when PlayHead is reachable over HTTPS at its public address.
        </p>
      </div>
    </SettingsSection>
  )
}
