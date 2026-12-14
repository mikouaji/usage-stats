<script setup lang="ts">
import { computed } from "vue";
import type { Report } from "../../bindings/usage-stats/internal/usage/models";
import { absolute, clock, money, type DateStyle } from "../lib/format";
import LimitRow from "./LimitRow.vue";

const props = defineProps<{ report: Report; now: number; dates: DateStyle }>();
const emit = defineEmits<{ open: [url: string] }>();

// A failed read keeps the previous numbers; say how old they are.
const stale = computed(() => props.report.status !== "ok" && (props.report.limits?.length ?? 0) > 0);

// Limit resets you can use, in place of the plan name ("no resets",
// "1 reset, use by 2030-03-01"). Without reset data the plan shows.
const resets = computed(() => {
  const r = props.report.resets;
  if (!r || !r.eligible) return null;
  const live = (r.grants ?? []).filter((g) => !g.endsAt || new Date(g.endsAt).getTime() > props.now);
  const usable = live.filter((g) => g.left > 0 && !g.paused);
  const left = usable.reduce((n, g) => n + g.left, 0);
  const ends = usable.map((g) => g.endsAt).filter((e): e is string => !!e).sort();
  let text = left === 0 ? "no resets" : left === 1 ? "1 reset" : `${left} resets`;
  if (r.cooldownUntil && new Date(r.cooldownUntil).getTime() > props.now) text += `, next after ${clock(r.cooldownUntil)}`;
  else if (left > 0 && ends.length) text += `, use by ${absolute(ends[0]).slice(0, 10)}`;
  return { text, left };
});

// The header's right side: Claude's limit resets in place of its plan, and
// balances ahead of the plan ("Zen $12.40, Go").
const headerNote = computed(() => {
  const balances = (props.report.balances ?? []).map((b) => `${b.label} ${money(b.amount, b.currency || "USD")}`);
  const parts = [...balances, resets.value?.text ?? props.report.plan];
  if (stale.value && props.report.updatedAt) parts.push(`as of ${clock(props.report.updatedAt)}`);
  return parts.filter(Boolean).join(", ");
});

const headerNoteTitle = computed(() => {
  const lines = [props.report.plan ? `Plan: ${props.report.plan}` : ""];
  for (const g of props.report.resets?.grants ?? []) lines.push(`${g.label}: ${g.left} of ${g.total} left`);
  return lines.filter(Boolean).join("\n");
});
</script>

<template>
  <section class="us-provider" :aria-label="report.name">
    <header class="us-provider-head">
      <button v-if="report.link" class="us-name" type="button" :title="`Open ${report.link}`" @click="emit('open', report.link)">
        {{ report.name }}
      </button>
      <h2 v-else class="us-name">{{ report.name }}</h2>
      <span class="us-plan" :class="{ 'is-some': (resets?.left ?? 0) > 0 }" :title="headerNoteTitle">{{ headerNote }}</span>
    </header>

    <p v-if="report.message" class="us-message" :class="{ 'is-error': report.status === 'error' }">{{ report.message }}</p>

    <div class="us-limits">
      <LimitRow v-for="l in report.limits ?? []" :key="l.id" :limit="l" :now="now" :stale="stale" :dates="dates" />
    </div>
  </section>
</template>
