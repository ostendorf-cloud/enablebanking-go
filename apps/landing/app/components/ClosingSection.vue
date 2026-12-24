<!-- SPDX-License-Identifier: Apache-2.0 -->
<script setup lang="ts">
import { ArrowRight } from '@lucide/vue'
import { present } from '../../shared/links'

const { t } = useI18n()
const links = useSiteLinks()
</script>

<template>
  <!-- Without both addresses there is nothing to act on, so the section is absent. -->
  <template v-for="any in present(links.docs, links.repository)" :key="any">
  <section :data-ss-any="any" aria-labelledby="closing" class="px-4 py-20 text-center sm:px-6 sm:py-28">
    <SectionHeading id="closing" :title="t('closing.title')" :intro="t('closing.text')" />
    <div class="mt-9 flex flex-wrap items-center justify-center gap-3">
      <template v-for="href in present(links.docs)" :key="href">
        <UiButton as-child size="lg">
          <a :href="href">{{ t('closing.docs') }}<ArrowRight aria-hidden="true" /></a>
        </UiButton>
      </template>
      <template v-for="href in present(links.repository)" :key="href">
        <UiButton as-child size="lg" variant="outline">
          <a :href="href"><GithubMark />{{ t('closing.source') }}</a>
        </UiButton>
      </template>
    </div>
  </section>
  </template>
</template>
