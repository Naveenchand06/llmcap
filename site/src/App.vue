<script setup>
import { computed, onMounted, ref } from 'vue'
import { PORTFOLIO, REPO, SEAL, flags, installs, machines, parts, sources } from './data.js'
import Code from './components/Code.vue'
import FitDemo from './components/FitDemo.vue'
import Pills from './components/Pills.vue'
import Report from './components/Report.vue'
import ThemeToggle from './components/ThemeToggle.vue'
import Video from './components/Video.vue'

const nav = [['#try', 'Try it'], ['#output', 'Output'], ['#how', 'How it works'], ['#options', 'Options']]
const method = ref('brew')
const machineId = ref('gaming')
const machine = computed(() => machines.find((m) => m.id === machineId.value))
// Few Linux machines have Homebrew, so start with the script there.
onMounted(() => {
  if (/Linux/.test(navigator.userAgent) && !/Android/.test(navigator.userAgent)) method.value = 'script'
})
</script>

<template>
  <div class="relative overflow-x-clip">
    <div class="aurora" aria-hidden="true" />

    <header class="sticky top-0 z-20 border-b border-line/70 bg-ink/85 backdrop-blur">
      <div class="wrap flex h-16 items-center gap-6">
        <a href="#top" class="flex items-center gap-2.5 text-xl font-semibold tracking-tight"><img src="/favicon.svg" alt="" width="28" height="28" />llmcap</a>
        <nav class="hidden gap-6 text-[.95rem] text-muted md:flex" aria-label="Sections">
          <a v-for="[href, name] in nav" :key="href" :href="href" class="transition-colors hover:text-text">{{ name }}</a>
        </nav>
        <div class="ml-auto flex items-center gap-2 sm:gap-3">
          <a :href="PORTFOLIO" class="link text-[.95rem] font-medium">naveenops.com</a>
          <a :href="REPO" class="btn hidden px-4 py-1.5 text-[.95rem] sm:inline-flex">GitHub</a>
          <ThemeToggle />
        </div>
      </div>
    </header>

    <main id="top" class="relative">
      <section class="wrap pt-14 pb-20 sm:pt-20">
        <h1 class="max-w-4xl text-[2.6rem] leading-[1.02] font-semibold tracking-[-.035em] sm:text-7xl">Know what fits before you download.</h1>
        <p class="mt-6 max-w-2xl text-lg text-muted sm:text-xl">llmcap reads your CPU, RAM and GPU, then prints the largest local LLM your machine can run, for each quantization and context size, with a speed estimate.</p>

        <div id="install" class="mt-9 max-w-3xl">
          <Pills v-model="method" :options="installs.map((i) => ({ id: i.id, label: i.name }))" label="Choose how to install" />
          <Code v-for="i in installs" :key="i.id" class="mt-3" :hidden="method !== i.id" wrap :label="i.label" :code="i.code" />
          <p class="mt-4 text-muted">Then run <code class="code text-text">llmcap</code>. You can also <a :href="`${REPO}/releases/latest`" class="link">download a binary</a> or <a :href="REPO" class="link">read the code</a>.</p>
        </div>
      </section>

      <section id="video" class="wrap py-20 text-center">
        <h2>llmcap in one minute</h2>
        <p class="lead mx-auto">A short video on what llmcap is.</p>
        <Video class="mx-auto mt-10 max-w-4xl" />
      </section>

      <section id="try" class="wrap py-20">
        <h2>Try it on one of these machines</h2>
        <p class="lead">More context leaves less room for the model. Fewer bits per weight make room for a bigger one. Pick a row to see where the memory goes.</p>
        <FitDemo v-model="machineId" class="mt-10" />
      </section>

      <section id="output" class="wrap py-20">
        <h2>One command, the whole answer</h2>
        <p class="lead">This is the full report for the machine you picked above. The last line is the short version.</p>
        <Report class="mt-10" :title="machine.label" :text="machine.report" />
        <p class="mt-5 max-w-2xl text-muted">llmcap is a single binary with no dependencies. It makes no network calls and sends no telemetry.</p>
      </section>

      <section id="how" class="wrap py-20">
        <h2>What it reads from your machine</h2>
        <p class="lead">It needs no root access. If a tool is missing, llmcap says so in a note and carries on.</p>
        <div class="mt-10 border-t border-line">
          <div class="hidden grid-cols-[11rem_1fr_1fr] gap-8 border-b border-line py-3 text-sm text-muted md:grid" aria-hidden="true"><span /><span>macOS</span><span>Linux</span></div>
          <div v-for="s in sources" :key="s.name" class="grid gap-x-8 gap-y-2 border-b border-line py-5 md:grid-cols-[11rem_1fr_1fr]">
            <h3>{{ s.name }}</h3>
            <p class="text-muted"><span class="block text-sm font-medium text-text md:sr-only">macOS</span>{{ s.mac }}</p>
            <p class="text-muted"><span class="block text-sm font-medium text-text md:sr-only">Linux</span>{{ s.linux }}</p>
          </div>
        </div>
      </section>

      <section class="wrap grid gap-12 py-20 lg:grid-cols-[1fr_1.35fr]">
        <div>
          <h2>Three things have to fit in memory</h2>
          <p class="lead">llmcap searches for the largest model whose total stays within your budget. There is no model catalogue, so the answer does not go out of date when new models appear.</p>
          <p class="mt-4 max-w-2xl text-muted">Speed comes from memory bandwidth, because every new token reads all the weights once.</p>
        </div>
        <ul class="card divide-y divide-line">
          <li v-for="p in parts" :key="p.name" class="grid grid-cols-[.75rem_minmax(0,1fr)] gap-x-4 px-5 py-4">
            <span class="mt-2 size-3 rounded-sm" :class="p.tone" aria-hidden="true" />
            <span><span class="font-semibold">{{ p.name }}</span><span class="block text-[.95rem] text-muted">{{ p.text }}</span><code class="mt-1.5 block font-mono text-[.82rem] leading-relaxed">{{ p.code }}</code></span>
          </li>
        </ul>
      </section>

      <section id="options" class="wrap grid gap-12 py-20 lg:grid-cols-[1fr_1.35fr]">
        <div class="min-w-0">
          <h2>Plan for hardware you don't own yet</h2>
          <p class="lead">Set the memory yourself to see what an upgrade would run. The sizes follow your numbers. The speed still comes from the machine you are on, and llmcap tells you so.</p>
          <Code class="mt-7" label="A 48 GB card and 128 GB of RAM" code="llmcap --vram 48G --ram 128G" />
        </div>
        <dl class="self-start border-t border-line">
          <div v-for="f in flags" :key="f.flag" class="grid gap-x-6 gap-y-1 border-b border-line py-3.5 sm:grid-cols-[14rem_1fr]">
            <dt class="font-mono text-sm leading-7">{{ f.flag }}</dt>
            <dd class="text-muted">{{ f.text }}</dd>
          </div>
        </dl>
      </section>

      <section class="wrap py-20">
        <h2>An estimate, not a benchmark</h2>
        <p class="lead">Leave some headroom. These are the cases where the real result differs most.</p>
        <div class="mt-10 grid gap-x-12 gap-y-8 md:grid-cols-3">
          <div><h3>Your runtime</h3><p class="mt-2 text-muted">llama.cpp, MLX, vLLM and Ollama use different buffers. Batch size and drivers matter too.</p></div>
          <div><h3>Unusual models</h3><p class="mt-2 text-muted">Older models such as Llama 2 7B need about four times the KV cache. Mixture-of-experts models run much faster than shown.</p></div>
          <div><h3>Busy or tiny cases</h3><p class="mt-2 text-muted">VRAM that other programs hold is not subtracted. For models under 1B, the CPU is the limit, so read the speed as an upper bound.</p></div>
        </div>
      </section>
    </main>

    <footer class="relative mt-10 border-t border-line">
      <div class="aurora aurora-end" aria-hidden="true" />
      <div class="wrap relative flex flex-wrap items-end justify-between gap-8 py-16">
        <div>
          <p class="text-2xl font-semibold tracking-tight">Built by Naveenchand R B</p>
          <p class="mt-2 max-w-md text-muted">DevSecOps and cloud platform engineer. Also by me: <a :href="SEAL" class="link">llmseal</a>, a security gateway for LLM APIs.</p>
        </div>
        <div class="flex flex-wrap gap-3">
          <a :href="PORTFOLIO" class="btn btn-main">naveenops.com</a>
          <a :href="REPO" class="btn bg-panel">GitHub</a>
        </div>
      </div>
    </footer>
  </div>
</template>
