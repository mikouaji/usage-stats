<script setup lang="ts">
import { computed } from "vue";
import type { Report } from "../../bindings/usage-stats/internal/usage/models";
import { clock, type DateStyle } from "../lib/format";
import LimitRow from "./LimitRow.vue";

const props = defineProps<{ reports: Report[]; now: number; dates: DateStyle }>();

function note(r: Report): string {
  if (r.status === "unconfigured") return "not signed in";
  if (r.status !== "ok") return `no data, next try ${clock(r.nextAt)}`;
  return r.message || "no 5-hour limit";
}

// The 5-hour limit of each service.
const rows = computed(() =>
  props.reports.map((r) => ({ report: r, limit: (r.limits ?? []).find((l) => l.window === "five_hour") })),
);
</script>

<template>
  <div class="us-limits">
    <template v-for="row in rows" :key="row.report.id">
      <LimitRow
        v-if="row.limit"
        :limit="row.limit"
        :label="row.report.shortName"
        :now="now"
        :stale="row.report.status !== 'ok'"
        :dates="dates"
      />
      <div v-else class="us-extra" :title="row.report.message">
        <span class="us-label">{{ row.report.shortName }}</span>
        <span class="us-extra-note">{{ note(row.report) }}</span>
        <span class="us-extra-value">—</span>
      </div>
    </template>
  </div>
</template>
