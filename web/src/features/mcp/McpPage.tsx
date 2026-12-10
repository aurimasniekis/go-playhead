import { Box } from 'lucide-react'
import * as React from 'react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { can, useSession } from '@/lib/session'
import { ActivityCard } from './ActivityCard'
import { AssistantsCard } from './AssistantsCard'
import { ConnectCard } from './ConnectCard'
import { CreateAssistantDialog, type IssuedToken } from './CreateAssistantDialog'
import { SignInConnectCard } from './SignInConnectCard'
import { ToolsCard } from './ToolsCard'

/** McpPage: connect an assistant, see who is connected and what it did, browse the tools. */
export function McpPage() {
  const { data: s } = useSession()
  const canTokens = can(s, 'tokens.manage')
  const [creating, setCreating] = React.useState(false)
  // The new token lives in component state only: it is gone when the page is left.
  const [issued, setIssued] = React.useState<IssuedToken>()
  return (
    <PageContainer>
        <PageHeader title="MCP" icon={Box} back={{ to: '/more', label: 'More' }} description="Connect an AI assistant over the Model Context Protocol and see what it has been doing." />
        <div className="flex flex-col gap-8 pb-10">
          <SignInConnectCard origin={window.location.origin} />
          <ConnectCard origin={window.location.origin} issued={issued} canCreate={canTokens} onCreate={() => setCreating(true)} onClear={() => setIssued(undefined)} />
          <div className="grid items-start gap-8 lg:grid-cols-2">
            <AssistantsCard canManage={canTokens} onCreate={() => setCreating(true)} />
            <ActivityCard canRead={can(s, 'audit.read')} />
          </div>
          <ToolsCard />
        </div>
        <CreateAssistantDialog
          open={creating}
          onOpenChange={setCreating}
          onCreated={(t) => {
            setCreating(false)
            setIssued(t)
          }}
        />
    </PageContainer>
  )
}
