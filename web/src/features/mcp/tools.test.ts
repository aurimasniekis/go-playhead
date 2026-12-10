import { describe, expect, it } from 'vitest'
import { filterTools, groupTools, parseTools, toolNames, type OpenAPIDoc } from './tools'

const doc: OpenAPIDoc = {
  paths: {
    '/items': {
      get: { operationId: 'find-tracks', summary: 'Find tracks', 'x-mcp-tool': 'find_tracks', 'x-mcp-class': 'read', 'x-permission': 'library.read' },
      post: { operationId: 'save-track', summary: 'Save a track', 'x-mcp-tool': 'save_track', 'x-mcp-class': 'write', 'x-permission': 'library.write' },
    },
    '/items/{id}': {
      delete: { operationId: 'remove-track', summary: 'Remove a track', 'x-mcp-tool': 'remove_track', 'x-mcp-class': 'destructive', 'x-permission': 'library.write' },
    },
    '/tokens': { get: { operationId: 'list-tokens', summary: 'List API tokens', 'x-permission': 'tokens.manage' } },
    '/odd': { get: { operationId: 'odd', 'x-mcp-tool': 'odd', 'x-mcp-class': 'mystery' } },
  },
}

describe('parseTools', () => {
  it('keeps only operations with a tool name and a known class, sorted by name', () => {
    expect(parseTools(doc).map((t) => t.name)).toEqual(['find_tracks', 'remove_track', 'save_track'])
  })
  it('copes with a missing document', () => {
    expect(parseTools(undefined)).toEqual([])
  })
})

describe('groupTools', () => {
  it('orders Read, Write, Destructive and drops empty groups', () => {
    const g = groupTools(parseTools(doc))
    expect(g.map((x) => [x.kind, x.tools.map((t) => t.name)])).toEqual([
      ['read', ['find_tracks']],
      ['write', ['save_track']],
      ['destructive', ['remove_track']],
    ])
    expect(groupTools(parseTools(doc).filter((t) => t.kind === 'read')).map((x) => x.kind)).toEqual(['read'])
  })
})

describe('filterTools', () => {
  const tools = parseTools(doc)
  it('returns everything for an empty query', () => {
    expect(filterTools(tools, '  ')).toHaveLength(3)
  })
  it.each([
    ['save track', ['save_track']],
    ['REMOVE', ['remove_track']],
    ['library.write', ['remove_track', 'save_track']],
    ['nothing here', []],
  ])('matches %s', (q, want) => {
    expect(filterTools(tools, q).map((t) => t.name)).toEqual(want)
  })
})

describe('toolNames', () => {
  it('maps operation ids to tool names', () => {
    expect(toolNames(parseTools(doc)).get('save-track')).toBe('save_track')
  })
})
