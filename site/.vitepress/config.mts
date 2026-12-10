// Adapted from the sibling project go-orbit's site/.vitepress/config.mts (Apache-2.0, same author).
import { defineConfig } from 'vitepress';
import { withMermaid } from 'vitepress-plugin-mermaid';

const repo = 'https://github.com/aurimasniekis/go-playhead';

// The pages of ../docs are included into site pages (<!--@include: ...-->), not copied. They link to each other with
// relative paths (install.md, ../contracts/events.md); these tables say which site page holds each of them.
const guidePages: Record<string, string> = {
  'what-is-playhead': '/guide/what-is-playhead',
  'try-locally': '/guide/try-locally',
  'web-ui': '/guide/web-ui',
  statistics: '/guide/statistics',
  import: '/guide/import',
  mcp: '/guide/mcp',
  pulse: '/guide/pulse',
  install: '/operators/install',
  'spotify-app': '/operators/spotify-app',
  configuration: '/operators/configuration',
  security: '/operators/security',
  backup: '/operators/backup',
  upgrade: '/operators/upgrade',
};
const contractPages: Record<string, string> = {
  events: '/reference/events',
};
const referencePages: Record<string, string> = {
  'mcp-tools': '/reference/mcp-tools',
};

// rewriteDocLink maps a relative link written for the repository to its place on the site, or returns undefined to
// leave the link alone. Site pages themselves link with absolute paths (/guide/mcp), which never match.
export function rewriteDocLink(href: string): string | undefined {
  if (/^([a-z][a-z0-9+.-]*:|\/|#)/i.test(href)) return undefined;
  const [, rawPath, hash = ''] = href.match(/^([^#]*)(#.*)?$/)!;
  const path = rawPath.replace(/^\.\//, '');

  let m = path.match(/^(?:\.\.\/|docs\/)?contracts\/([a-z0-9-]+)\.md$/);
  if (m && contractPages[m[1]]) return contractPages[m[1]] + hash;
  m = path.match(/^(?:\.\.\/|docs\/)?reference\/([a-z0-9-]+)\.md$/);
  if (m && referencePages[m[1]]) return referencePages[m[1]] + hash;
  m = path.match(/^(?:(?:\.\.\/|docs\/)?guides\/)?([a-z0-9-]+)\.md$/);
  if (m && guidePages[m[1]]) return guidePages[m[1]] + hash;

  if (/^(?:\.\.\/|docs\/)?DECISIONS\.md$/.test(path)) return '/development/decisions' + hash;
  if (/^(?:\.\.\/)*CHANGELOG\.md$/.test(path)) return '/development/changelog' + hash;
  if (/^(?:\.\.\/)*README\.md$/.test(path)) {
    return hash === '#known-limits' ? '/reference/limits' : repo + '/blob/main/README.md' + hash;
  }
  // The generated example files are shown whole on the configuration keys page; the OpenAPI document becomes the
  // HTTP API page.
  if (/^(?:\.\.\/)+(?:playhead\.example\.yaml|\.env\.example)$/.test(path)) return '/reference/configuration' + hash;
  if (/^(?:\.\.\/)+api\/openapi\.yaml$/.test(path)) return '/reference/api' + hash;
  // A file of the repository outside docs/ (../../deploy/Dockerfile, ../../SECURITY.md from docs/guides/).
  m = path.match(/^(?:\.\.\/)+([A-Za-z0-9_.][A-Za-z0-9_./-]*)$/);
  if (m) return repo + '/blob/main/' + m[1] + hash;
  return undefined;
}

// The guides in ../docs show screenshots as plain images, so that they also render on GitHub:
//   ![alt](../../site/public/screenshots/now-playing.png "caption")
//   <img src="../../site/public/screenshots/phone-now-playing.png" alt="alt" title="caption" width="260">
// On the site both forms become the <Shot> component (theme/Shot.vue), which serves the file from public/.
const attr = (s: string) => s.replace(/&/g, '&amp;').replace(/"/g, '&quot;').replace(/</g, '&lt;');
const shot = (name: string, alt: string, caption?: string) =>
  '<Shot name="' + name + '" alt="' + attr(alt) + '"' + (caption ? ' caption="' + attr(caption) + '"' : '') + ' />';
export function shotsFromImages(src: string): string {
  return src
    .replace(
      /!\[([^\]]*)\]\((?:\.\.\/)*site\/public\/screenshots\/([a-z0-9-]+)\.png(?:\s+"([^"]*)")?\)/g,
      (_, alt, name, caption) => shot(name, alt, caption),
    )
    .replace(/<img\s+src="(?:\.\.\/)*site\/public\/screenshots\/([a-z0-9-]+)\.png"([^>]*)>/g, (_, name, rest) =>
      shot(name, rest.match(/\balt="([^"]*)"/)?.[1] ?? '', rest.match(/\btitle="([^"]*)"/)?.[1]),
    );
}

export function githubSlug(text: string): string {
  return text
    .trim()
    .toLowerCase()
    .replace(/[^\p{L}\p{N}\s_-]/gu, '')
    .replace(/\s/g, '-');
}

const inlineTags = new Set([
  'a', 'abbr', 'b', 'badge', 'br', 'code', 'del', 'em', 'i', 'img', 'ins', 'kbd', 'mark', 's', 'shot', 'small',
  'span', 'strong', 'sub', 'sup', 'u', 'wbr',
]);

export default withMermaid(
  defineConfig({
    title: 'PlayHead',
    description:
      'A long-term Spotify listening tracker: what you play, for years, in one place. One Go binary on SQLite with a web UI, statistics, an MCP server for your assistants and Pulse events.',
    lang: 'en-US',
    // GitHub Pages project site: https://aurimasniekis.github.io/go-playhead/
    base: '/go-playhead/',
    cleanUrls: true,
    lastUpdated: false,
    srcExclude: ['README.md'],
    head: [
      ['link', { rel: 'icon', type: 'image/svg+xml', href: '/go-playhead/logo.svg' }],
      ['meta', { name: 'theme-color', content: '#0F1115' }],
    ],
    // PlayHead is dark only, and so is this site: no theme switch.
    appearance: 'force-dark',
    markdown: {
      theme: 'github-dark-default',
      // Shiki has no Caddyfile grammar. This small one marks comments, so the reverse-proxy example in the install
      // guide builds without a warning.
      languages: [
        {
          name: 'caddyfile',
          scopeName: 'source.caddyfile',
          patterns: [{ name: 'comment.line.number-sign.caddyfile', match: '#.*$' }],
          repository: {},
        },
      ],
      // Heading anchors as GitHub makes them, so a link such as mcp.md#connect-by-signing-in in ../docs resolves both in
      // the repository and here.
      anchor: { slugify: githubSlug },
      toc: { slugify: githubSlug },
      config: (md) => {
        md.core.ruler.before('normalize', 'playhead-shots', (state) => {
          state.src = shotsFromImages(state.src);
        });
        // Generated pages (docs/reference/mcp-tools.md) hold placeholders such as <id> outside code. They are not
        // HTML: show them as text instead of handing Vue an unknown, unclosed element.
        md.renderer.rules.html_inline = (tokens, idx) => {
          const content = tokens[idx].content;
          const tag = content.match(/^<\/?([A-Za-z][\w-]*)/)?.[1].toLowerCase();
          return tag && !inlineTags.has(tag) ? md.utils.escapeHtml(content) : content;
        };
        // Inline code may wrap after _ . / and : so a long key, variable or path does not force a table wider than
        // the page. <wbr> adds no character, so copying the text is unchanged.
        const codeInline = md.renderer.rules.code_inline!;
        md.renderer.rules.code_inline = (tokens, idx, options, env, self) =>
          codeInline(tokens, idx, options, env, self).replace(
            /(<code[^>]*>)([\s\S]*?)(<\/code>)/,
            (_m, open, body, close) => open + body.replace(/([_./:])(?=[A-Za-z0-9{<&])/g, '$1<wbr>') + close,
          );
        const original = md.renderer.rules.link_open!;
        md.renderer.rules.link_open = (tokens, idx, options, env, self) => {
          const href = tokens[idx].attrGet('href');
          const target = href ? rewriteDocLink(href) : undefined;
          if (target) tokens[idx].attrSet('href', target);
          return original(tokens, idx, options, env, self);
        };
      },
    },
    // Mermaid is one large chunk, loaded only by the pages that draw a diagram.
    vite: { build: { chunkSizeWarningLimit: 4000 } },
    mermaid: {
      theme: 'base',
      themeVariables: {
        darkMode: true,
        background: '#0F1115',
        primaryColor: '#212632',
        primaryTextColor: '#F3F4F6',
        primaryBorderColor: '#6366F1',
        secondaryColor: '#161920',
        tertiaryColor: '#161920',
        lineColor: '#9CA3AF',
        textColor: '#F3F4F6',
        mainBkg: '#212632',
        nodeBorder: '#6366F1',
        clusterBkg: '#161920',
        clusterBorder: '#3A404D',
        edgeLabelBackground: '#161920',
        actorBkg: '#212632',
        actorBorder: '#6366F1',
        actorTextColor: '#F3F4F6',
        signalColor: '#9CA3AF',
        signalTextColor: '#F3F4F6',
        labelBoxBkgColor: '#161920',
        labelTextColor: '#F3F4F6',
        noteBkgColor: '#161920',
        noteTextColor: '#F3F4F6',
        noteBorderColor: '#3A404D',
        // A system font: Mermaid measures labels before a web font has loaded, which cuts them off.
        fontFamily: 'system-ui, -apple-system, "Segoe UI", Roboto, sans-serif',
      },
    },
    themeConfig: {
      logo: { src: '/logo.svg', alt: '' },
      nav: [
        { text: 'Guide', link: '/guide/what-is-playhead' },
        { text: 'Operators', link: '/operators/install' },
        { text: 'Reference', link: '/reference/api' },
        { text: 'Development', link: '/development/testing' },
      ],
      sidebar: [
        {
          text: 'Guide',
          items: [
            { text: 'What is PlayHead?', link: '/guide/what-is-playhead' },
            { text: 'Try it locally', link: '/guide/try-locally' },
            { text: 'The web UI', link: '/guide/web-ui' },
            { text: 'Statistics', link: '/guide/statistics' },
            { text: 'Import your history', link: '/guide/import' },
            { text: 'MCP for assistants', link: '/guide/mcp' },
            { text: 'Pulse events', link: '/guide/pulse' },
          ],
        },
        {
          text: 'Operators',
          items: [
            { text: 'Installation', link: '/operators/install' },
            { text: 'Spotify app setup', link: '/operators/spotify-app' },
            { text: 'Configuration', link: '/operators/configuration' },
            { text: 'Security', link: '/operators/security' },
            { text: 'Backup and restore', link: '/operators/backup' },
            { text: 'Upgrading', link: '/operators/upgrade' },
          ],
        },
        {
          text: 'Reference',
          items: [
            { text: 'HTTP API', link: '/reference/api' },
            { text: 'MCP tools', link: '/reference/mcp-tools' },
            { text: 'Configuration keys', link: '/reference/configuration' },
            { text: 'Events', link: '/reference/events' },
            { text: 'Known limits', link: '/reference/limits' },
          ],
        },
        {
          text: 'Development',
          items: [
            { text: 'Building and testing', link: '/development/testing' },
            { text: 'Decisions', link: '/development/decisions' },
            { text: 'Publishing the site', link: '/development/publishing' },
            { text: 'Release notes', link: '/development/changelog' },
          ],
        },
      ],
      outline: { level: [2, 3] },
      socialLinks: [{ icon: 'github', link: repo }],
      search: { provider: 'local' },
      footer: { message: 'Apache-2.0', copyright: '© 2026 Aurimas Niekis' },
    },
  }),
);
