/** Ready-to-paste connection snippets for MCP clients. Pure functions, so they are easy to test. */

export const TOKEN_PLACEHOLDER = '<your-token>'

/** mcpUrl is the Streamable HTTP endpoint of this server. */
export function mcpUrl(origin: string): string {
  return `${origin.replace(/\/+$/, '')}/api/v1/mcp`
}

export type SnippetId = 'claude-code' | 'json' | 'stdio'

export interface Snippet {
  id: SnippetId
  label: string
  /** One line above the block. */
  hint: string
  /** Where the block goes, shown as the code block's caption. */
  caption: string
  code: string
}

/** snippets builds the tabs; `token` is substituted when given, else a visible placeholder stays. */
export function snippets(origin: string, token?: string): Snippet[] {
  const url = mcpUrl(origin)
  const t = token || TOKEN_PLACEHOLDER
  const json = JSON.stringify({ mcpServers: { playhead: { type: 'http', url, headers: { Authorization: `Bearer ${t}` } } } }, null, 2)
  return [
    {
      id: 'claude-code',
      label: 'Claude Code',
      hint: 'Run this once in your terminal.',
      caption: 'Terminal',
      code: `claude mcp add --transport http playhead ${url} --header "Authorization: Bearer ${t}"`,
    },
    {
      id: 'json',
      label: 'JSON config',
      hint: 'For Claude Desktop and any client that reads an mcpServers block over HTTP.',
      caption: 'mcp.json',
      code: json,
    },
    {
      id: 'stdio',
      label: 'stdio',
      hint: 'For local agents that start a command. The token goes in the environment, never in arguments.',
      caption: 'Shell',
      code: `export PLAYHEAD_ENDPOINT=${origin.replace(/\/+$/, '')}\nexport PLAYHEAD_TOKEN=${t}\nplayhead mcp stdio`,
    },
  ]
}

export interface TokenPreset {
  id: 'full' | 'read'
  label: string
  description: string
  grants: string[]
}

export const PRESETS: TokenPreset[] = [
  { id: 'full', label: 'Full access', description: 'Read and control playback, read and change your library, read your history.', grants: ['playback.read', 'playback.control', 'library.read', 'library.write', 'history.read'] },
  { id: 'read', label: 'Read only', description: 'See what is playing, and read your library and history. Nothing can be changed.', grants: ['playback.read', 'library.read', 'history.read'] },
]
