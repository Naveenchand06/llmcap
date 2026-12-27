<script setup>
import { ref } from 'vue'
import { VIDEO_ID } from '../data.js'

const playing = ref(false)
// A modified click keeps the link's own behaviour, such as opening a new tab.
function play(e) {
  if (e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return
  e.preventDefault()
  playing.value = true
}
</script>

<template>
  <!-- Nothing loads from YouTube until play is pressed. Without JavaScript this is a plain link. -->
  <div class="card aspect-video overflow-hidden">
    <iframe v-if="playing" class="size-full" :src="`https://www.youtube-nocookie.com/embed/${VIDEO_ID}?autoplay=1&rel=0`" title="llmcap in one minute" allow="autoplay; encrypted-media; fullscreen; picture-in-picture" allowfullscreen />
    <a v-else :href="`https://www.youtube.com/watch?v=${VIDEO_ID}`" class="group relative block size-full" @click="play">
      <img src="/video.jpg" alt="" width="1280" height="720" loading="lazy" class="size-full object-cover" />
      <span class="absolute bottom-3 left-3 inline-flex items-center gap-2 rounded-full bg-text px-4 py-2 text-sm font-medium text-ink transition-transform group-hover:scale-105 sm:bottom-5 sm:left-5">
        <svg viewBox="0 0 12 12" class="size-3 fill-current" aria-hidden="true"><path d="M2 1l9 5-9 5z" /></svg>
        Play video
      </span>
    </a>
  </div>
</template>
