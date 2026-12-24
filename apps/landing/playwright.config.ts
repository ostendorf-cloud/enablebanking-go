// SPDX-License-Identifier: Apache-2.0

import { execFileSync } from 'node:child_process'
import { defineConfig, devices } from '@playwright/test'

// The suite runs against the real server: the pinned `static-server` from the PATH serves the build
// with the manifest of the image, as the container does. `task check:landing-e2e` builds first.

// A free port, picked once for each run. The workers load this file again and read it from the
// environment.
const freePort = () =>
  execFileSync(process.execPath, [
    '-e',
    "const s = require('node:net').createServer(); s.listen(0, '127.0.0.1', () => { process.stdout.write(String(s.address().port)); s.close() })",
  ]).toString()
process.env.E2E_LANDING_PORT ??= freePort()
// A second server without any address, as a container that sets none and removes the default.
process.env.E2E_LANDING_EMPTY_PORT ??= freePort()
const address = `127.0.0.1:${process.env.E2E_LANDING_PORT}`
const emptyAddress = `127.0.0.1:${process.env.E2E_LANDING_EMPTY_PORT}`

const server = (listen: string, variables: Record<string, string>) => ({
  command: 'static-server serve',
  url: `http://${listen}/en-US/`,
  reuseExistingServer: false,
  env: {
    STATIC_SERVER_DIR: '.output/public',
    STATIC_SERVER_MANIFEST: '../../build/landing/static-server.yaml',
    STATIC_SERVER_LISTEN_ADDR: listen,
    STATIC_SERVER_PUBLIC_URL: `http://${listen}`,
    ...variables,
  },
})

export default defineConfig({
  testDir: 'e2e',
  testMatch: '**/*.spec.ts',
  fullyParallel: true,
  retries: 0,
  reporter: [['list']],
  use: { baseURL: `http://${address}`, trace: 'off' },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: [
    server(address, {
      STATIC_SERVER_VAR_DOCS_URL: 'https://docs.example.com',
      STATIC_SERVER_VAR_REPOSITORY_URL: 'https://github.com/example/enablebanking-go',
      // One legal address is set and one is empty.
      STATIC_SERVER_VAR_IMPRINT_URL: 'https://example.com/imprint',
    }),
    server(emptyAddress, {}),
  ],
})
