<!-- SPDX-License-Identifier: Apache-2.0 -->
<script setup lang="ts">
import { ArrowRight } from '@lucide/vue'
import { present } from '../../shared/links'
import { install, printBooked } from '../../content/snippets'

const { t } = useI18n()
const links = useSiteLinks()
</script>

<template>
  <section class="hero-bg px-4 pt-16 pb-16 sm:px-6 sm:pt-24 sm:pb-24">
    <div class="mx-auto max-w-3xl text-center">
      <h1 class="text-4xl font-semibold tracking-tighter text-balance sm:text-6xl">{{ t('hero.title') }}</h1>
      <p class="mx-auto mt-6 max-w-2xl text-lg text-muted-foreground text-pretty sm:text-xl">
        {{ t('hero.lead') }}
      </p>
      <div class="mx-auto mt-9 max-w-2xl text-left">
        <CodePanel
          :code="install"
          :title="t('hero.installTitle')"
          :copy-label="t('copy.label')"
          :copied-label="t('copy.done')"
        />
      </div>
      <template v-for="any in present(links.docs, links.repository)" :key="any">
      <div :data-ss-any="any" class="mt-8 flex flex-wrap items-center justify-center gap-3">
        <template v-for="href in present(links.docs)" :key="href">
          <UiButton as-child size="lg">
            <a :href="href">{{ t('hero.docs') }}<ArrowRight aria-hidden="true" /></a>
          </UiButton>
        </template>
        <template v-for="href in present(links.repository)" :key="href">
          <UiButton as-child size="lg" variant="outline">
            <a :href="href"><GithubMark />{{ t('hero.source') }}</a>
          </UiButton>
        </template>
      </div>
      </template>
    </div>
    <div class="mx-auto mt-14 max-w-4xl sm:mt-20">
      <WindowFrame :title="t('hero.windowTitle')">
        <pre
          class="p-4 font-mono text-xs leading-relaxed whitespace-pre-wrap [overflow-wrap:anywhere] sm:p-6 sm:text-sm"
          tabindex="0"
          role="region"
          :aria-label="t('hero.windowTitle')"
        >{{ printBooked }}</pre>
      </WindowFrame>
    </div>
  </section>
</template>
