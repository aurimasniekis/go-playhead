<script setup lang="ts">
// Adapted from the sibling project go-orbit's site (Apache-2.0, same author).
import { computed } from 'vue';
import { withBase } from 'vitepress';

// A screenshot from public/screenshots: a capture of the real web UI running against the fake Spotify with an
// invented listening history (scripts/take-shots.mjs). PlayHead is dark only, so there is one image per shot. Names
// that start with "phone-" are 390 px wide captures (taken at 2x) and are shown narrow.
const props = defineProps<{ name: string; alt: string; caption?: string }>();
const phone = computed(() => props.name.startsWith('phone-'));
</script>

<template>
  <figure class="playhead-shot" :class="{ 'playhead-shot-phone': phone }">
    <img
      :src="withBase(`/screenshots/${name}.png`)"
      :alt="alt"
      loading="lazy"
      :width="phone ? 780 : 1440"
      :height="phone ? 1688 : 900"
    />
    <figcaption v-if="caption">{{ caption }}</figcaption>
  </figure>
</template>
