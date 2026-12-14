<script setup lang="ts">
import { computed } from "vue";
import type { Limit } from "../../bindings/usage-stats/internal/usage/models";
import { absolute, elapsed, nextReset, percent, resetText, resetTitle, type DateStyle } from "../lib/format";

const props = defineProps<{ limit: Limit; now: number; stale?: boolean; dates: DateStyle; label?: string }>();

const used = computed(() => props.limit.percent);
const levelClass = computed(() => (props.limit.level && props.limit.level !== "normal" ? `is-${props.limit.level}` : ""));

const resetsAt = computed(() => nextReset(props.limit.resetsAt, props.limit.window, props.limit.windowSeconds, props.now));
const resetPassed = computed(() => !!resetsAt.value && new Date(resetsAt.value).getTime() <= props.now);

// Share of the window that has passed, for the pace tick.
const windowElapsed = computed(() => (resetPassed.value ? null : elapsed(resetsAt.value, props.limit.windowSeconds, props.now)));

const dateTitle = computed(() => {
  if (!resetsAt.value) return "";
  if (resetPassed.value) return `Reset at ${absolute(resetsAt.value)}. The next window starts with your next request.`;
  return resetTitle(resetsAt.value, props.now, props.dates);
});

const meterTitle = computed(() => {
  if (windowElapsed.value == null) return "";
  const ahead = used.value != null && used.value / 100 > windowElapsed.value + 0.02;
  return `${Math.round(windowElapsed.value * 100)}% of this window has passed. ${
    ahead ? "You're using it faster than it refills." : "You're within pace."
  }`;
});
</script>

<template>
  <div class="us-limit" :class="[levelClass, { 'is-stale': stale }]">
    <span class="us-label" :title="limit.label">{{ label ?? limit.label }}</span>
    <div class="us-meter" role="meter" :aria-valuenow="used ?? undefined" aria-valuemin="0" aria-valuemax="100" :aria-label="limit.label" :title="meterTitle">
      <div v-if="(used ?? 0) > 0" class="us-fill" :style="{ width: `${Math.min(used ?? 0, 100)}%` }" />
      <div v-if="windowElapsed != null" class="us-tick" :style="{ left: `${windowElapsed * 100}%` }" />
    </div>
    <span class="us-pct">{{ used == null ? "—" : percent(used) }}</span>
    <time v-if="resetsAt" class="us-date" :datetime="resetsAt" :title="dateTitle">
      {{ resetPassed ? absolute(resetsAt).slice(11) : resetText(resetsAt, now, dates) }}
    </time>
    <span v-else class="us-date">{{ limit.note }}</span>
  </div>
</template>
