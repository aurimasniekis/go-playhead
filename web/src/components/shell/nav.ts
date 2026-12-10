import type { LucideIcon } from 'lucide-react'
import { BarChart3, Box, Cable, Disc3, FileUp, Heart, History, KeyRound, ListMusic, Music, Search, Settings, ShieldCheck, UserRound, Users } from 'lucide-react'
import type { Permission, SessionInfo } from '@/lib/session'
import { can } from '@/lib/session'

export interface NavItem {
  id: string
  to: string
  label: string
  icon: LucideIcon
  /** Hidden unless the session holds this permission. */
  perm?: Permission
  /** Extra words for search-style matching. */
  keywords?: string[]
  /** Shortcut shown in tooltips (registered in the shell). */
  shortcut?: string
  description?: string
}

export interface NavSection {
  id: 'main' | 'system' | 'account'
  label: string
  items: NavItem[]
}

/**
 * The one navigation definition shared by the desktop sidebar, the mobile
 * "More" screen and the settings sub-navigation.
 */
export const mainNav: NavSection = {
  id: 'main',
  label: 'Listen',
  items: [
    { id: 'now-playing', to: '/', label: 'Now playing', icon: Disc3, keywords: ['spotify', 'player', 'current'], shortcut: 'g n', description: 'What is playing right now' },
    { id: 'history', to: '/history', label: 'History', icon: History, perm: 'history.read', keywords: ['plays', 'listened', 'recent'], shortcut: 'g h', description: 'Everything you have listened to' },
    { id: 'stats', to: '/stats', label: 'Statistics', icon: BarChart3, perm: 'history.read', keywords: ['charts', 'top', 'totals'], shortcut: 'g t', description: 'Listening statistics over time' },
    { id: 'search', to: '/search', label: 'Search', icon: Search, perm: 'playback.read', keywords: ['find', 'tracks', 'albums', 'artists'], shortcut: '/', description: 'Find tracks, albums and artists' },
    { id: 'playlists', to: '/playlists', label: 'Playlists', icon: ListMusic, perm: 'library.read', keywords: ['library', 'saved'], shortcut: 'g p', description: 'Your playlists and library' },
    { id: 'liked', to: '/liked', label: 'Liked songs', icon: Heart, perm: 'library.read', keywords: ['saved', 'favourites', 'favorites', 'library', 'tracks'], shortcut: 'g l', description: 'The tracks you have saved' },
  ],
}

export const systemNav: NavSection = {
  id: 'system',
  label: 'System',
  items: [
    { id: 'mcp', to: '/mcp', label: 'MCP', icon: Box, perm: 'tokens.manage', keywords: ['assistant', 'claude', 'agent', 'model context protocol'], description: 'Connect your AI assistant' },
    { id: 'settings', to: '/settings', label: 'Settings', icon: Settings, keywords: ['preferences'], shortcut: 'g s', description: 'Account, security and access' },
  ],
}

/** Settings pages: the desktop sub-navigation and the mobile settings list. */
export const settingsNav: NavSection = {
  id: 'account',
  label: 'Settings',
  items: [
    { id: 'profile', to: '/settings/profile', label: 'Profile', icon: UserRound, keywords: ['account', 'name', 'install'], description: 'Your account and this device' },
    { id: 'security', to: '/settings/security', label: 'Security', icon: ShieldCheck, keywords: ['password', 'two-factor', '2fa', 'totp', 'sessions', 'sso', 'oidc'], description: 'Password, two-factor and sessions' },
    { id: 'spotify', to: '/settings/spotify', label: 'Spotify', icon: Music, perm: 'settings.read', keywords: ['account', 'connect', 'tracking', 'authorise'], description: 'The connected account and tracking' },
    { id: 'import', to: '/settings/import', label: 'Import', icon: FileUp, perm: 'history.read', keywords: ['upload', 'export', 'streaming history', 'zip'], description: 'Add your Spotify streaming history' },
    { id: 'tokens', to: '/settings/tokens', label: 'API tokens', icon: KeyRound, perm: 'tokens.manage', keywords: ['mcp', 'bearer'], description: 'Access for scripts and assistants' },
    { id: 'apps', to: '/settings/apps', label: 'Connected apps', icon: Cable, perm: 'tokens.manage', keywords: ['mcp', 'oauth', 'claude', 'cursor', 'sign in'], description: 'Apps connected by signing in' },
    { id: 'users', to: '/settings/users', label: 'Users', icon: Users, perm: 'users.manage', keywords: ['members', 'admin'], description: 'Who can sign in' },
  ],
}

export function visible(items: NavItem[], session: SessionInfo | undefined): NavItem[] {
  return items.filter((i) => !i.perm || can(session, i.perm))
}
