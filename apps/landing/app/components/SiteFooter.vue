<!-- SPDX-License-Identifier: Apache-2.0 -->
<script setup lang="ts">
import { present } from '../../shared/links'

const { t } = useI18n()
const links = useSiteLinks()

const linkClass =
  'rounded-sm underline-offset-4 hover:underline focus-visible:ring-[3px] focus-visible:ring-ring/50 focus-visible:outline-none'

type Item = { href: string; label: string }
const set = (items: { href: string | null; label: string }[]) =>
  items.filter((item): item is Item => item.href !== null)

const main = computed(() =>
  set([
    { href: links.value.docs, label: t('footer.docs') },
    { href: links.value.repository, label: t('footer.github') },
    { href: links.value.license, label: t('footer.license') },
  ]),
)

// The imprint and the privacy policy are hosted by the operator. They show when the settings of
// the running image name them, and they are absent otherwise.
const legal = computed(() =>
  set([
    { href: links.value.imprint, label: t('footer.imprint') },
    { href: links.value.privacy, label: t('footer.privacy') },
  ]),
)
</script>

<template>
  <footer class="border-t px-4 py-10 sm:px-6">
    <div class="mx-auto flex max-w-6xl flex-col gap-6 sm:flex-row sm:items-start sm:justify-between">
      <div class="flex flex-col gap-2">
        <span class="flex items-center gap-2 font-semibold">
          <BrandMark />
          {{ t('app.name') }}
        </span>
        <p class="text-sm text-muted-foreground">{{ t('footer.copyright') }}</p>
      </div>
      <div class="flex flex-col gap-3 sm:items-end">
        <template v-for="any in present(...main.map((item) => item.href))" :key="any">
          <nav :data-ss-any="any" :aria-label="t('footer.label')">
            <ul class="flex flex-wrap gap-x-6 gap-y-2 text-sm">
              <li v-for="item in main" :key="item.href" :data-ss-any="item.href">
                <a :class="linkClass" :href="item.href">{{ item.label }}</a>
              </li>
            </ul>
          </nav>
        </template>
        <template v-for="any in present(...legal.map((item) => item.href))" :key="any">
          <nav :data-ss-any="any" :aria-label="t('footer.legalLabel')">
            <ul class="flex flex-wrap gap-x-6 gap-y-2 text-sm text-muted-foreground">
              <li v-for="item in legal" :key="item.href" :data-ss-any="item.href">
                <a :class="linkClass" :href="item.href" target="_blank" rel="noopener noreferrer"
                  >{{ item.label }}<span class="sr-only"> {{ t('footer.newTab') }}</span></a
                >
              </li>
            </ul>
          </nav>
        </template>
      </div>
    </div>
  </footer>
</template>
