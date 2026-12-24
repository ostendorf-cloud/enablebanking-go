// SPDX-License-Identifier: Apache-2.0

import { readFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import { install, printBooked } from '../content/snippets'

const read = (path: string) => readFileSync(new URL(`../../../${path}`, import.meta.url), 'utf8')

/** The fenced code blocks of a Markdown file, without the indent of a list item. */
function blocks(path: string): string[] {
  return [...read(path).matchAll(/^( *)```[a-z]*\n([\s\S]*?)\n\1```$/gm)].map((match) => {
    const indent = match[1] ?? ''
    return (match[2] ?? '')
      .split('\n')
      .map((line) => line.slice(line.startsWith(indent) ? indent.length : 0))
      .join('\n')
  })
}

// Every snippet of the page is a code block of the documentation, in both languages.
describe('the snippets of the page', () => {
  for (const folder of ['docs', 'docs/de']) {
    it(`${folder}: the install command is the one of the install page`, () => {
      expect(blocks(`${folder}/01.getting-started/2.install.md`)).toContain(install)
    })

    it(`${folder}: the function of the hero is the one of the transactions guide`, () => {
      expect(blocks(`${folder}/02.guides/4.read-transactions.md`)).toContain(printBooked)
    })
  }
})
