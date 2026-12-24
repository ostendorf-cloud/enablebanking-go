// SPDX-License-Identifier: Apache-2.0

// `task landing:og-images`: makes the picture for link previews, one for each language.
//
// A link preview wants a picture of 1200 by 630 pixels from the own origin. The picture shows the
// name, the headline of the page and the `go get` line, drawn as SVG and saved as
// PNG. The texts come from the message files, so the picture says what the page says. The files are
// committed: a build needs no font. Run it again after the headline or the line changed.
import { mkdir, readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import sharp from 'sharp'
import { install } from '../content/snippets.ts'
import { locales } from '../shared/settings.ts'
import { ogHeight, ogName, ogWidth } from '../shared/og.ts'

const outDir = fileURLToPath(new URL('../public/og', import.meta.url))
const localeDir = fileURLToPath(new URL('../i18n/locales', import.meta.url))

// The colors of the light theme of the page. This script is the only place besides the token file.
const background = '#ffffff'
const foreground = '#1d2024'
const accent = '#00656e'
const muted = '#5c6670'
const panel = '#f1f3f5'


const escape = (text: string) => text.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;')

/** Breaks a text into lines of at most `width` characters, at spaces. */
export function wrap(text: string, width: number): string[] {
  const out: string[] = []
  let line = ''
  for (const word of text.split(' ')) {
    if (line !== '' && `${line} ${word}`.length > width) {
      out.push(line)
      line = word
    } else {
      line = line === '' ? word : `${line} ${word}`
    }
  }
  if (line !== '') out.push(line)
  return out
}

function svg(title: string): string {
  const titleLines = wrap(title, 34)
    .map((text, i) => `<text x="72" y="${190 + i * 66}" font-size="56" font-weight="700" fill="${foreground}">${escape(text)}</text>`)
    .join('')
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${ogWidth}" height="${ogHeight}" viewBox="0 0 ${ogWidth} ${ogHeight}" font-family="-apple-system, 'Segoe UI', Helvetica, Arial, sans-serif">
<defs><radialGradient id="glow" cx="50%" cy="0%" r="75%"><stop offset="0" stop-color="${accent}" stop-opacity="0.22"/><stop offset="1" stop-color="${accent}" stop-opacity="0"/></radialGradient></defs>
<rect width="${ogWidth}" height="${ogHeight}" fill="${background}"/>
<rect width="${ogWidth}" height="${ogHeight}" fill="url(#glow)"/>
<g transform="translate(72 56) scale(1.5)"><rect width="32" height="32" rx="7" fill="${accent}"/><path fill="${background}" d="M16 5 27 11v2H5v-2z"/><path fill="${background}" d="M8 15h3v8H8zM14.5 15h3v8h-3zM21 15h3v8h-3zM5 24h22v3H5z"/></g>
<text x="136" y="92" font-size="32" font-weight="700" fill="${accent}">enablebanking-go</text>
${titleLines}
<rect x="72" y="456" width="1056" height="100" rx="16" fill="${panel}"/>
<text x="104" y="515" font-family="Menlo, Consolas, monospace" font-size="28" fill="${foreground}">$ ${escape(install)}</text>
<text x="1128" y="60" text-anchor="end" font-size="24" fill="${muted}">Apache-2.0</text>
</svg>`
}

await mkdir(outDir, { recursive: true })
for (const locale of locales) {
  const messages = JSON.parse(await readFile(join(localeDir, `${locale}.json`), 'utf8')) as {
    hero: { title: string }
  }
  const target = join(outDir, ogName(locale))
  await sharp(Buffer.from(svg(messages.hero.title))).png({ compressionLevel: 9 }).toFile(target)
  console.log(`og-image: ${locale} -> ${target}`)
}
