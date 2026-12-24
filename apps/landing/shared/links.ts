// SPDX-License-Identifier: Apache-2.0

import { docsLink, type Settings } from './settings'

export interface SiteLinks {
  docs: string | null
  repository: string | null
  license: string | null
  imprint: string | null
  privacy: string | null
}

/**
 * The links of the page. A link is null when its address is empty, and the page then renders no
 * element for it. The file server leaves no element in the HTML for it either.
 */
export function siteLinks(settings: Settings, locale: string): SiteLinks {
  const repository = settings.repositoryUrl || null
  return {
    docs: docsLink(settings, locale),
    repository,
    license: repository ? `${repository}/blob/main/LICENSE` : null,
    imprint: settings.imprintUrl || null,
    privacy: settings.privacyUrl || null,
  }
}

/**
 * The addresses that are set, as one value: a list with it, or an empty list when none is set.
 *
 * A template renders an optional element with `v-for` over this list and not with `v-if`. The file
 * server removes the element of an empty address from the built page, and what is left has to be
 * what the browser renders. `v-for` over an empty list leaves the same two markers on both sides.
 * `v-if` expects a placeholder comment that is not there, and the browser then repeats the
 * elements that follow.
 */
export function present(...hrefs: (string | null)[]): string[] {
  const set = hrefs.filter(Boolean).join(' ')
  return set ? [set] : []
}
