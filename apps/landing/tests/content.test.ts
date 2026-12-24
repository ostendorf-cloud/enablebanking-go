// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { compareLocales, flatten, type Messages } from '../scripts/i18n-check-lib'
import { ogHeight, ogName, ogWidth } from '../shared/og'
import { locales } from '../shared/settings'

const file = (path: string) => readFileSync(new URL(path, import.meta.url))
const messages = (locale: string) => ({
  name: locale,
  messages: flatten(JSON.parse(file(`../i18n/locales/${locale}.json`).toString()) as Messages),
})

describe('the message files', () => {
  it('have the same keys and placeholders', () => {
    expect(compareLocales(messages('en-US'), [messages('de-DE')])).toEqual([])
  })
})

describe('the preview pictures', () => {
  for (const locale of locales) {
    it(`${locale} is a PNG of the size the platforms ask for`, () => {
      const data = file(`../public/og/${ogName(locale)}`)
      expect(data.subarray(1, 4).toString()).toBe('PNG')
      expect([data.readUInt32BE(16), data.readUInt32BE(20)]).toEqual([ogWidth, ogHeight])
    })
  }
})
