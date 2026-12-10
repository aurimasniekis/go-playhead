import { spawn, type ChildProcess } from 'node:child_process'
import { closeSync, mkdirSync, openSync, readFileSync, rmSync } from 'node:fs'
import net from 'node:net'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

/**
 * One server per spec file and project, each with its own port and a fresh
 * data directory, so specs never see each other's data (and a second run
 * starts from the same state as the first).
 *
 *   PLAYHEAD_BIN  the binary (default ../bin/playhead, built by `make build`)
 *   E2E_DATA_DIR  root for the per-server data directories (default web/.e2e/data)
 *
 * The binary has no demo command, so each server is set up the way an
 * operator would: `playhead admin bootstrap` creates the administrator in a
 * fresh database, then `playhead serve` runs on that database. Both read the
 * same PLAYHEAD_* environment.
 */

const here = path.dirname(fileURLToPath(import.meta.url))
export const BIN = process.env.PLAYHEAD_BIN ?? path.join(here, '..', '..', 'bin', 'playhead')
const DATA_ROOT = process.env.E2E_DATA_DIR ?? path.join(here, '..', '.e2e', 'data')

/** The administrator every server starts with. */
export const ADMIN = { username: 'admin', password: 'playhead-e2e-password' }

export interface PlayHeadServer {
  url: string
  dataDir: string
  stop: () => Promise<void>
}

const running = new Set<ChildProcess>()
// A worker that dies without tearing down its fixtures must not leave servers behind.
process.on('exit', () => {
  for (const c of running) c.kill('SIGKILL')
})

function freePort(): Promise<number> {
  return new Promise((resolve, reject) => {
    const s = net.createServer()
    s.unref()
    s.on('error', reject)
    s.listen(0, '127.0.0.1', () => {
      const port = (s.address() as net.AddressInfo).port
      s.close(() => resolve(port))
    })
  })
}

async function ready(url: string, child: ChildProcess, logFile: string): Promise<void> {
  const deadline = Date.now() + 20_000
  while (Date.now() < deadline) {
    if (child.exitCode !== null) throw new Error(`playhead serve exited with ${child.exitCode}:\n${tail(logFile)}`)
    try {
      const r = await fetch(`${url}/readyz`)
      if (r.ok) return
    } catch {
      // not listening yet
    }
    await new Promise((r) => setTimeout(r, 50))
  }
  throw new Error(`playhead serve did not become ready at ${url}:\n${tail(logFile)}`)
}

function tail(file: string): string {
  try {
    return readFileSync(file, 'utf8').split('\n').slice(-20).join('\n')
  } catch {
    return ''
  }
}

/** serverEnv is the configuration of one server; the same for bootstrap and serve so they share a database. */
function serverEnv(port: number, dataDir: string): NodeJS.ProcessEnv {
  return {
    ...process.env,
    PLAYHEAD_HTTP_LISTEN: `127.0.0.1:${port}`,
    PLAYHEAD_HTTP_PUBLIC_URL: `http://127.0.0.1:${port}`,
    // Empty: /healthz and /readyz are served on the main listener.
    PLAYHEAD_HTTP_MANAGEMENT_LISTEN: '',
    PLAYHEAD_DATABASE_PATH: path.join(dataDir, 'playhead.db'),
    // The browser reaches the server over plain http.
    PLAYHEAD_AUTH_COOKIE_SECURE: 'false',
    PLAYHEAD_ADMIN_PASSWORD: ADMIN.password,
  }
}

/** bootstrapAdmin creates the administrator in the empty database. */
function bootstrapAdmin(env: NodeJS.ProcessEnv, logFile: string): Promise<void> {
  return new Promise((resolve, reject) => {
    const fd = openSync(logFile, 'a')
    const child = spawn(BIN, ['admin', 'bootstrap', '--username', ADMIN.username], { env, stdio: ['ignore', fd, fd] })
    closeSync(fd)
    child.on('error', reject)
    child.on('exit', (code) => (code === 0 ? resolve() : reject(new Error(`playhead admin bootstrap exited with ${code}:\n${tail(logFile)}`))))
  })
}

/** startServer starts `playhead serve` on a free port with a fresh data directory named after `name`. */
export async function startServer(name: string): Promise<PlayHeadServer> {
  const dataDir = path.join(DATA_ROOT, name)
  rmSync(dataDir, { recursive: true, force: true })
  mkdirSync(dataDir, { recursive: true })
  const logFile = path.join(dataDir, 'server.log')
  let lastErr: unknown
  // The port is free when picked but could be taken before the server binds it; try again then.
  for (let attempt = 0; attempt < 3; attempt++) {
    const port = await freePort()
    const url = `http://127.0.0.1:${port}`
    const env = serverEnv(port, dataDir)
    if (attempt === 0) await bootstrapAdmin(env, logFile)
    const fd = openSync(logFile, 'a')
    const child = spawn(BIN, ['serve'], { env, stdio: ['ignore', fd, fd] })
    closeSync(fd)
    running.add(child)
    child.on('exit', () => running.delete(child))
    try {
      await ready(url, child, logFile)
    } catch (e) {
      lastErr = e
      child.kill('SIGKILL')
      continue
    }
    const stop = () =>
      new Promise<void>((resolve) => {
        if (child.exitCode !== null || child.signalCode !== null) return resolve()
        const t = setTimeout(() => child.kill('SIGKILL'), 5_000)
        child.once('exit', () => {
          clearTimeout(t)
          resolve()
        })
        child.kill('SIGTERM')
      })
    return { url, dataDir, stop }
  }
  throw lastErr
}
