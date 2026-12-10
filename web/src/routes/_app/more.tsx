import { createFileRoute } from '@tanstack/react-router'
import { LogOut } from 'lucide-react'
import { ListGroup, ListRow } from '@/components/shell/ListGroup'
import { mainNav, settingsNav, systemNav, visible } from '@/components/shell/nav'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Avatar } from '@/components/ui/avatar'
import { useSignOut } from '@/features/auth/useSignOut'
import { InstallRow } from '@/components/shell/InstallRow'
import { useConnection } from '@/lib/connection'
import { displayName, useSession } from '@/lib/session'
import { ConnectionDot } from '@/components/shell/UserMenu'

export const Route = createFileRoute('/_app/more')({ component: More })

/** Pages that already have a tab in the phone tab bar. */
const MOBILE_TABS = ['now-playing', 'history', 'stats', 'search']

/** More: the phone menu for the remaining pages, System and the account. */
function More() {
  const { data: s } = useSession()
  const signOut = useSignOut()
  const conn = useConnection()
  const main = visible(mainNav.items, s).filter((n) => !MOBILE_TABS.includes(n.id))
  const system = visible(systemNav.items, s).filter((n) => n.id !== 'settings')
  const settings = visible(settingsNav.items, s)
  const name = displayName(s?.user)
  return (
    <PageContainer>
      <PageHeader title="More" />
      <div className="flex flex-col gap-6">
        <div className="flex items-center gap-3 rounded-lg border border-subtle bg-surface p-3">
          <Avatar name={name || '?'} size="lg" />
          <div className="min-w-0 flex-1">
            <p className="truncate text-[15px] font-medium text-primary">{name}</p>
            <p className="truncate font-mono text-micro text-muted">@{s?.user?.username}</p>
          </div>
          <span role="status" className="flex items-center gap-2 text-meta font-normal text-muted">
            <ConnectionDot state={conn.state} />
            {conn.label}
          </span>
        </div>
        <InstallRow />
        {main.length > 0 && (
          <ListGroup label={mainNav.label}>
            {main.map((n) => (
              <ListRow key={n.id} to={n.to} icon={n.icon} label={n.label} description={n.description} />
            ))}
          </ListGroup>
        )}
        <ListGroup label={systemNav.label}>
          {system.map((n) => (
            <ListRow key={n.id} to={n.to} icon={n.icon} label={n.label} description={n.description} />
          ))}
        </ListGroup>
        <ListGroup label="Settings">
          {settings.map((n) => (
            <ListRow key={n.id} to={n.to} icon={n.icon} label={n.label} />
          ))}
        </ListGroup>
        <ListGroup>
          <ListRow icon={LogOut} label="Sign out" onClick={() => void signOut()} destructive />
        </ListGroup>
      </div>
    </PageContainer>
  )
}
