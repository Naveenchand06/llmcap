<script setup>
import { computed, ref, watch } from 'vue'
import { contexts, machines } from '../data.js'
import Pills from './Pills.vue'

const machineId = defineModel({ required: true })
const ctx = ref(1)
const modeIndex = ref(0)
const quant = ref('Q4_K_M')

const machine = computed(() => machines.find((m) => m.id === machineId.value))
watch(machineId, () => (modeIndex.value = 0))
const mode = computed(() => machine.value.modes[modeIndex.value] ?? machine.value.modes[0])
const cell = computed(() => mode.value.rows.find((r) => r.quant === quant.value).cells[ctx.value])
const used = computed(() => cell.value.weights + cell.value.kv + cell.value.overhead)

// The scale stays the same for all context sizes, so the bars can be compared.
const longest = computed(() => Math.max(...mode.value.rows.flatMap((r) => r.cells.map((c) => c.params))))

const where = { GPU: 'on the GPU', 'CPU-only': 'on the CPU', 'Partial offload': 'split between GPU and RAM' }
const size = (p) => (p ? `${p}B` : 'none')
const speed = (t) => (t < 10 ? t.toFixed(1) : Math.round(t))
const gb = (n) => `${n.toFixed(1)} GB`
const pct = (n) => `${(100 * n) / mode.value.budget}%`

const segments = computed(() => {
  const c = cell.value
  if (!c.params) return []
  return [
    { name: 'Weights', value: c.weights, at: 0, fill: 'fill-weights', dot: 'bg-weights' },
    { name: 'KV cache', value: c.kv, at: c.weights, fill: 'fill-kv', dot: 'bg-kv' },
    { name: 'Overhead', value: c.overhead, at: c.weights + c.kv, fill: 'fill-overhead', dot: 'bg-overhead' },
  ]
})
</script>

<template>
  <div>
    <Pills v-model="machineId" :options="machines" label="Choose a machine" />

    <div class="gate mt-5 grid rounded-2xl lg:grid-cols-[17.5rem_minmax(0,1fr)]">
      <section class="border-b border-line p-5 sm:p-6 lg:border-r lg:border-b-0">
        <h3>llmcap finds</h3>
        <dl class="mt-3 grid gap-x-6 gap-y-2 text-[.95rem] sm:grid-cols-2 lg:grid-cols-1">
          <div v-for="[name, value] in machine.facts" :key="name" class="flex justify-between gap-4 lg:block">
            <dt class="text-muted lg:text-sm">{{ name }}</dt>
            <dd class="text-right font-medium lg:text-left">{{ value }}</dd>
          </div>
        </dl>
      </section>

      <section class="min-w-0 p-5 sm:p-6">
        <div class="flex flex-wrap gap-x-8 gap-y-4">
          <div>
            <p class="mb-1.5 text-sm text-muted">Context, in tokens</p>
            <Pills v-model="ctx" small :options="contexts.map((label, id) => ({ id, label }))" label="Choose a context size" />
          </div>
          <div v-if="machine.modes.length > 1">
            <p class="mb-1.5 text-sm text-muted">Where it runs</p>
            <Pills v-model="modeIndex" small :options="machine.modes.map((m, id) => ({ id, label: m.mode === 'GPU' ? 'GPU only' : 'GPU and RAM' }))" label="Choose where the model runs" />
          </div>
        </div>

        <div class="mt-7" aria-live="polite">
          <template v-if="cell.params">
            <p class="flex flex-wrap items-baseline gap-x-4">
              <span class="text-6xl font-semibold tracking-tight sm:text-7xl">{{ size(cell.params) }}</span>
              <span class="text-lg">parameters at {{ quant }}</span>
            </p>
            <p class="mt-2 text-muted">About {{ speed(cell.tok) }} tokens per second, {{ where[mode.mode] }}.</p>
          </template>
          <p v-else class="text-xl font-semibold">Nothing fits at {{ quant }} with this much context.</p>
        </div>

        <div class="mt-6">
          <p class="flex flex-wrap justify-between gap-x-4 text-sm"><span class="text-muted">Memory used</span><span class="tabular-nums">{{ gb(cell.params ? used : 0) }} of {{ gb(mode.budget) }}</span></p>
          <svg class="bar mt-2 h-6 w-full rounded" aria-hidden="true">
            <rect width="100%" height="100%" class="fill-well" />
            <rect v-for="s in segments" :key="s.name" :x="pct(s.at)" :width="pct(s.value)" height="100%" class="stroke-panel" :class="s.fill" stroke-width="2" />
          </svg>
          <ul class="mt-3 flex flex-wrap gap-x-6 gap-y-1 text-sm">
            <li v-for="s in segments" :key="s.name" class="flex items-center gap-2"><span class="size-2.5 rounded-sm" :class="s.dot" aria-hidden="true" /><span class="text-muted">{{ s.name }}</span><span class="tabular-nums">{{ gb(s.value) }}</span></li>
          </ul>
        </div>

        <div class="mt-8">
          <div class="grid grid-cols-[3.4rem_minmax(0,1fr)_3.4rem_2.6rem] sm:grid-cols-[4.5rem_minmax(0,1fr)_3.75rem_4.5rem] gap-x-2 border-b border-line px-1.5 sm:px-2 pb-2 text-sm text-muted sm:gap-x-4" aria-hidden="true"><span>Quant</span><span class="col-span-2">Largest model</span><span class="text-right">Tok/s</span></div>
          <button
            v-for="r in mode.rows" :key="r.quant" type="button" :aria-pressed="r.quant === quant"
            class="grid min-h-11 w-full grid-cols-[3.4rem_minmax(0,1fr)_3.4rem_2.6rem] sm:grid-cols-[4.5rem_minmax(0,1fr)_3.75rem_4.5rem] items-center gap-x-2 rounded-lg px-1.5 sm:px-2 text-left text-[.95rem] transition-colors hover:bg-well sm:gap-x-4"
            :class="r.quant === quant && 'bg-well'"
            @click="quant = r.quant"
          >
            <span class="font-mono text-[.82rem] sm:text-sm" :class="r.quant === quant && 'font-bold'">{{ r.quant }}</span>
            <svg class="bar h-3 w-full" aria-hidden="true"><rect :width="`${(100 * r.cells[ctx].params) / longest}%`" height="100%" rx="3" class="fill-weights" /></svg>
            <span class="font-medium tabular-nums">{{ size(r.cells[ctx].params) }}</span>
            <span class="text-right text-muted tabular-nums">{{ r.cells[ctx].params ? `~${speed(r.cells[ctx].tok)}` : '' }}</span>
          </button>
        </div>
      </section>
    </div>
    <p class="mt-3 text-sm text-muted">Calculated by llmcap's own code for example machines. Free RAM and RAM speed are assumed here. On your machine, llmcap reads one and measures the other.</p>
  </div>
</template>
