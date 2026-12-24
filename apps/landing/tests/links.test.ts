// SPDX-License-Identifier: Apache-2.0

import { describe, expect, it } from 'vitest'
import { present, siteLinks } from '../shared/links'
import { readSettings, variables } from '../shared/settings'

describe('siteLinks', () => {
  it('has no legal link without a legal address', () => {
    const links = siteLinks(readSettings({}), 'en-US')
    expect(links.imprint).toBeNull()
    expect(links.privacy).toBeNull()
  })

  it('links the legal pages that have an address', () => {
    const settings = readSettings({ [variables.imprintUrl]: 'https://example.com/imprint' })
    const links = siteLinks(settings, 'de-DE')
    expect(links.imprint).toBe('https://example.com/imprint')
    expect(links.privacy).toBeNull()
  })

  it('links the license in the repository', () => {
    expect(siteLinks(readSettings({}), 'en-US').license).toBe(
      'https://github.com/ostendorf-cloud/enablebanking-go/blob/main/LICENSE',
    )
  })

  // The file server writes an empty value into the settings of a running image.
  it('has no link for an address that is empty at container start', () => {
    const empty = { ...readSettings({}), docsUrl: '', repositoryUrl: '' }
    expect(siteLinks(empty, 'de-DE')).toEqual({
      docs: null,
      repository: null,
      license: null,
      imprint: null,
      privacy: null,
    })
  })
})

describe('present', () => {
  it('is one value with the addresses that are set', () => {
    expect(present('https://example.com/a', null, 'https://example.com/b')).toEqual([
      'https://example.com/a https://example.com/b',
    ])
  })

  it('is empty without an address', () => {
    expect(present(null, '')).toEqual([])
  })
})
