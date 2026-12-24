<!-- SPDX-License-Identifier: Apache-2.0 -->
<script setup lang="ts">
// The documentation has no start page of its own, so its root leads straight to the first page of
// Getting started, in the language of the route. This page replaces the start page of the duxt
// layer (Nuxt's layer override). In the static export the redirect becomes a
// prerendered page with a meta refresh and a link, which needs no script.
const localeLink = useDuxtLink()

await navigateTo(localeLink('/getting-started/what-is-enablebanking-go'), { redirectCode: 301 })
</script>

<template>
  <div />
</template>
