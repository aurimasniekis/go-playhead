/// <reference lib="webworker" />
/**
 * PlayHead service worker (built by vite-plugin-pwa with injectManifest).
 *
 * It does two things: precaches the built assets, and answers page
 * navigations with the cached index.html so the installed app opens its shell
 * offline. Nothing under /api (sessions, auth, OIDC redirects, data) is cached
 * or intercepted; those requests go straight to the network.
 */
import { cleanupOutdatedCaches, createHandlerBoundToURL, precacheAndRoute } from 'workbox-precaching'
import { NavigationRoute, registerRoute } from 'workbox-routing'

declare const self: ServiceWorkerGlobalScope

/**
 * Paths the worker must never answer, even for navigations. /sign-in stays on
 * the network because the server may redirect it straight to single sign-on.
 * The OAuth endpoints are the server's too: an app that connects opens
 * /oauth/authorize in this browser, and the shell must not answer it (the
 * consent page, /oauth/consent, is part of the shell).
 */
const NETWORK_ONLY = [/^\/api\//, /^\/healthz/, /^\/readyz/, /^\/metrics/, /^\/sign-in/, /^\/oauth\/(authorize|token|register|revoke)/, /^\/\.well-known\//]

cleanupOutdatedCaches()
precacheAndRoute(self.__WB_MANIFEST)

registerRoute(new NavigationRoute(createHandlerBoundToURL('/index.html'), { denylist: NETWORK_ONLY }))

// The page asks a waiting worker to take over after the user accepts the update.
self.addEventListener('message', (event) => {
  if ((event.data as { type?: string } | undefined)?.type === 'SKIP_WAITING') void self.skipWaiting()
})
