<script setup>
import { onBeforeUnmount, onMounted, ref } from 'vue'
defineProps({ title: { type: String, required: true }, text: { type: String, required: true } })

// Phones are narrower than the report. Say so while there is more to the right.
const box = ref(null)
const more = ref(false)
const check = () => (more.value = box.value.scrollWidth - box.value.clientWidth - box.value.scrollLeft > 8)
let observer
onMounted(() => {
  observer = new ResizeObserver(check)
  observer.observe(box.value)
})
onBeforeUnmount(() => observer?.disconnect())
</script>

<template>
  <div class="card overflow-hidden">
    <div class="flex items-center justify-between gap-4 border-b border-line px-4 py-2.5 text-sm">
      <span class="text-muted">{{ title }}</span>
      <span class="shrink-0 font-medium transition-opacity" :class="more ? 'opacity-100' : 'opacity-0'" aria-hidden="true">Scroll →</span>
    </div>
    <pre ref="box" class="overflow-x-auto px-3 py-4 font-mono text-[clamp(.42rem,2.12vw,.84rem)] leading-relaxed sm:p-6" tabindex="0" @scroll.passive="check"><code>$ llmcap
{{ text }}</code></pre>
  </div>
</template>
