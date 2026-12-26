// SPDX-License-Identifier: Apache-2.0

import AxeBuilder from '@axe-core/playwright'
import { expect, test, type Page } from '@playwright/test'

const locales = [
  { code: 'en-US', heading: /Go client/, docs: 'Documentation', language: /^Language/, theme: /^Theme/ },
  { code: 'de-DE', heading: /Go-Client/, docs: 'Dokumentation', language: /^Sprache/, theme: /^Darstellung/ },
]

// Every test fails on a violation of the content security policy, a console error such as a
// hydration mismatch, a page error and a request to another origin.
let problems: string[] = []
const empty = `http://127.0.0.1:${process.env.E2E_LANDING_EMPTY_PORT}`
test.beforeEach(async ({ page, baseURL }) => {
  problems = []
  await page.addInitScript(() => {
    document.addEventListener('securitypolicyviolation', (event) => {
      console.error(`CSP violation: ${event.violatedDirective} ${event.blockedURI}`)
    })
  })
  page.on('console', (message) => {
    // The browser logs the status of the page of an unknown address, and Nuxt logs the error it shows.
    if (message.type() === 'error' && !page.url().endsWith('/no-such-page')) problems.push(message.text())
  })
  page.on('pageerror', (error) => problems.push(error.message))
  page.on('request', (request) => {
    const url = new URL(request.url())
    const own = [new URL(baseURL!).origin, new URL(empty).origin]
    if (url.protocol.startsWith('http') && !own.includes(url.origin)) {
      problems.push(`request to another origin: ${url.href}`)
    }
  })
})
test.afterEach(() => {
  expect(problems).toEqual([])
})

// The page is prerendered, so a click before it has loaded opens nothing: try again until it does.
async function open(page: Page, button: RegExp, item: string) {
  await expect(async () => {
    await page.getByRole('button', { name: button }).click()
    await expect(page.getByRole('menuitemradio', { name: item })).toBeVisible({ timeout: 1000 })
  }).toPass({ timeout: 15_000 })
  await page.getByRole('menuitemradio', { name: item }).click()
}

for (const locale of locales) {
  test.describe(locale.code, () => {
    test('shows the headline, the code and no accessibility finding', async ({ page }) => {
      await page.goto(`/${locale.code}/`)
      await expect(page.getByRole('heading', { level: 1 })).toHaveText(locale.heading)
      await expect(page.getByText('func printBooked')).toBeVisible()
      for (const colorScheme of ['light', 'dark'] as const) {
        await page.emulateMedia({ colorScheme })
        await page.reload()
        const result = await new AxeBuilder({ page }).analyze()
        expect(result.violations.map((v) => `${colorScheme} ${v.id}: ${v.help}`)).toEqual([])
      }
    })

    test('has the header in the order of the skill', async ({ page }) => {
      await page.goto(`/${locale.code}/`)
      const controls = page.getByRole('banner').locator('nav').locator('a, button')
      await expect(controls).toHaveCount(4)
      await expect(controls.nth(0)).toHaveText(locale.docs)
      await expect(controls.nth(0)).toHaveAttribute('href', /^https:\/\/docs\.example\.com/)
      await expect(controls.nth(1)).toHaveAccessibleName(locale.language)
      await expect(controls.nth(2)).toHaveAccessibleName(locale.theme)
      await expect(controls.nth(3)).toHaveAttribute('href', 'https://github.com/example/enablebanking-go')
    })

    test('copies the install command', async ({ page, context }) => {
      await context.grantPermissions(['clipboard-read', 'clipboard-write'])
      await page.goto(`/${locale.code}/`)
      const copy = page.getByRole('button', { name: /Copy to the clipboard|Zwischenablage/ })
      await expect(async () => {
        await copy.click()
        expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
          'go get github.com/ostendorf-cloud/enablebanking-go',
        )
      }).toPass({ timeout: 15_000 })
    })

    test('links to the imprint and not to a privacy policy that is not set', async ({ page }) => {
      await page.goto(`/${locale.code}/`)
      const footer = page.getByRole('contentinfo')
      await expect(footer.getByRole('link', { name: /Imprint|Impressum/ })).toHaveAttribute(
        'href',
        'https://example.com/imprint',
      )
      await expect(footer.getByRole('link', { name: /Privacy|Datenschutz/ })).toHaveCount(0)
    })
  })
}

// The file server removes the elements of an empty address. The browser has to take over what is
// left without a hydration mismatch, which would repeat controls.
for (const locale of locales) {
  test(`without any address the page has no link and no empty wrapper in ${locale.code}`, async ({ page }) => {
    await page.goto(`${empty}/${locale.code}/`)
    // The color mode control is named after the choice once the browser has taken over the page.
    await expect(page.getByRole('button', { name: /: System$/ })).toHaveCount(1)
    await expect(page.getByRole('banner').locator('nav').locator('a, button')).toHaveCount(2)
    await expect(page.getByRole('contentinfo').getByRole('navigation')).toHaveCount(0)
    await expect(page.getByRole('main').getByRole('heading', { level: 2 })).toHaveCount(3)
    await expect(page.locator('a[href^="http"]')).toHaveCount(0)
  })
}

test('the language control keeps the slash at the end of the address', async ({ page }) => {
  await page.goto('/en-US/')
  await open(page, /^Language/, 'Deutsch')
  await expect(page).toHaveURL(/\/de-DE\/$/)
  await expect(page.getByRole('heading', { level: 1 })).toHaveText(/Go-Client/)
})

test('the root page leads to a language', async ({ page }) => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/en-US\/$/)
})

test('the color mode control switches to dark and keeps the choice', async ({ page }) => {
  await page.goto('/en-US/')
  await open(page, /^Theme/, 'Dark')
  await expect(page.locator('html.dark')).toHaveCount(1)
  await page.reload()
  await expect(page.locator('html.dark')).toHaveCount(1)
})

test('an unknown address answers 404 with the page of the site', async ({ page }) => {
  const response = await page.goto('/no-such-page')
  expect(response?.status()).toBe(404)
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
})

// No text may be cut off: a code block wraps its long lines, and the page never scrolls sideways.
for (const width of [1440, 360]) {
  for (const locale of locales) {
    test(`nothing scrolls sideways at ${width} pixels in ${locale.code}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 900 })
      await page.goto(`/${locale.code}/`)
      const hidden = await page
        .locator('pre')
        .evaluateAll((nodes) => nodes.map((node) => node.scrollWidth - node.clientWidth))
      expect(hidden.length).toBe(2)
      expect(hidden.filter((value) => value > 1)).toEqual([])
      const sideways = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)
      expect(sideways).toBeLessThanOrEqual(0)
    })
  }
}
