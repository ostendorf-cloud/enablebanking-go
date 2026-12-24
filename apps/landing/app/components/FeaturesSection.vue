<!-- SPDX-License-Identifier: Apache-2.0 -->
<script setup lang="ts">
import { Boxes, DatabaseZap, EyeOff, Repeat, Timer, TriangleAlert } from '@lucide/vue'

// What the module does for its caller. The keys are written out, so the check for unused keys sees
// them.
const { t } = useI18n()
const items = [
  { icon: DatabaseZap, title: 'features.state.title', text: 'features.state.text' },
  { icon: Timer, title: 'features.context.title', text: 'features.context.text' },
  { icon: TriangleAlert, title: 'features.errors.title', text: 'features.errors.text' },
  { icon: EyeOff, title: 'features.log.title', text: 'features.log.text' },
  { icon: Repeat, title: 'features.pages.title', text: 'features.pages.text' },
]
</script>

<template>
  <section aria-labelledby="features" class="band px-4 py-20 sm:px-6 sm:py-28">
    <SectionHeading
      id="features"
      :eyebrow="t('features.eyebrow')"
      :icon="Boxes"
      :title="t('features.title')"
      :intro="t('features.intro')"
    />
    <ul class="mx-auto mt-14 flex max-w-6xl flex-wrap justify-center gap-6">
      <li v-for="item in items" :key="item.title" class="w-full sm:w-[calc(50%-0.75rem)] lg:w-[calc(33.333%-1rem)]">
        <UiCard class="h-full gap-4 shadow-none">
          <UiCardHeader class="gap-4">
            <span class="flex size-10 items-center justify-center rounded-md bg-muted text-primary">
              <component :is="item.icon" class="size-5" aria-hidden="true" />
            </span>
            <UiCardTitle class="text-lg leading-snug">{{ t(item.title) }}</UiCardTitle>
          </UiCardHeader>
          <UiCardContent class="text-muted-foreground">{{ t(item.text) }}</UiCardContent>
        </UiCard>
      </li>
    </ul>
  </section>
</template>
