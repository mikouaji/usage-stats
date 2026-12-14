<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from "vue";
import { Events } from "@wailsio/runtime";
import * as AppService from "../bindings/usage-stats/appservice";
import { SettingsUpdate, UsageUpdate, WindowFit } from "../bindings/events";
import type { Snapshot } from "../bindings/usage-stats/internal/usage/models";
import type { Settings } from "../bindings/usage-stats/internal/config/models";
import { clock } from "./lib/format";
import { appearance } from "./lib/appearance";
import ProviderPanel from "./components/ProviderPanel.vue";
import CompactView from "./components/CompactView.vue";
import SettingsView from "./components/SettingsView.vue";

const snapshot = ref<Snapshot | null>(null);
const settings = ref<Settings | null>(null);
const view = ref<"usage" | "settings">("usage");
const settingsError = ref("");
const now = ref(Date.now());
const bar = ref<HTMLElement | null>(null);
const content = ref<HTMLElement | null>(null);

const compact = computed(() => !!settings.value?.compact && view.value === "usage");
const reports = computed(() => snapshot.value?.reports ?? []);
const lastUpdate = computed(() => {
  const times = reports.value.map((r) => r.updatedAt).filter(Boolean).sort();
  return times.length ? clock(times[times.length - 1]) : "";
});
const nextRefresh = computed(() => {
  const next = snapshot.value?.nextRefresh;
  return next && new Date(next).getTime() > now.value ? clock(next) : "";
});
// A short note after the refresh button skipped a service.
const notice = ref("");
let noticeTimer: number | undefined;

async function refresh() {
  const skipped = (await AppService.Refresh()) ?? [];
  const names = reports.value
    .filter((r) => skipped.includes(r.id))
    .map((r) => `${r.shortName} at ${clock(r.nextAt)}`);
  if (!names.length) return;
  notice.value = `Next read: ${names.join(", ")}`;
  window.clearTimeout(noticeTimer);
  noticeTimer = window.setTimeout(() => (notice.value = ""), 6000);
}

let clockTimer: number | undefined;
let resize: ResizeObserver | undefined;
const off: Array<() => void> = [];

onMounted(async () => {
  off.push(Events.On(UsageUpdate, (e) => (snapshot.value = e.data)));
  off.push(Events.On(SettingsUpdate, (e) => (settings.value = e.data)));
  off.push(Events.On(WindowFit, () => nextTick(fit)));
  clockTimer = window.setInterval(() => (now.value = Date.now()), 15000);
  window.addEventListener("keydown", onKey);
  [snapshot.value, settings.value] = await Promise.all([AppService.Snapshot(), AppService.Settings()]);
});

onUnmounted(() => {
  off.forEach((f) => f());
  window.clearInterval(clockTimer);
  resize?.disconnect();
  window.removeEventListener("keydown", onKey);
});

// Until the user resizes the window, it follows the content height.
watch(content, (el) => {
  resize?.disconnect();
  if (!el) return;
  resize = new ResizeObserver(() => fit());
  resize.observe(el);
});

function fit() {
  if (!content.value) return;
  const h = content.value.getBoundingClientRect().height + (bar.value?.getBoundingClientRect().height ?? 0) + 2;
  AppService.FitHeight(Math.ceil(h));
}

function onKey(e: KeyboardEvent) {
  if (e.key !== "Escape") return;
  if (view.value === "settings") view.value = "usage";
  else AppService.Hide();
}

async function saveSettings(next: Settings) {
  try {
    settings.value = await AppService.SaveSettings(next);
    settingsError.value = "";
    view.value = "usage";
  } catch (err) {
    settingsError.value = String(err);
  }
  await nextTick();
  fit();
}

function toggleSettings() {
  settingsError.value = "";
  view.value = view.value === "settings" ? "usage" : "settings";
}

function setCompact(on: boolean) {
  if (settings.value) settings.value = { ...settings.value, compact: on };
  AppService.SetCompact(on);
}
</script>

<template>
  <div
    class="us"
    :class="{ 'us-compact': compact }"
    :data-palette="appearance.palette"
    :data-font="appearance.font"
    :data-layout="appearance.layout"
  >
    <header v-if="!compact" ref="bar" class="us-bar">
      <span class="us-status" aria-live="polite">
        <template v-if="snapshot?.refreshing">Refreshing</template>
        <template v-else-if="notice">{{ notice }}</template>
        <template v-else-if="lastUpdate">Updated {{ lastUpdate }}<template v-if="nextRefresh">, next {{ nextRefresh }}</template></template>
      </span>
      <nav class="us-tools">
        <button type="button" title="Refresh now (a service waiting after a rate limit, or read in the last minute, is skipped)" aria-label="Refresh now" :class="{ 'us-spinning': snapshot?.refreshing }" @click="refresh">
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M13.5 8a5.5 5.5 0 1 1-1.6-3.9M13.5 2.5v3h-3" /></svg>
        </button>
        <button type="button" title="Compact" aria-label="Compact" @click="setCompact(true)">
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3 6h10M3 10h10" /></svg>
        </button>
        <button type="button" title="Settings" aria-label="Settings" :aria-pressed="view === 'settings'" @click="toggleSettings">
          <svg viewBox="0 0 16 16" aria-hidden="true">
            <path d="M2.5 4.5h6M11.5 4.5h2M2.5 11.5h2M7.5 11.5h6" />
            <circle cx="10" cy="4.5" r="1.5" />
            <circle cx="6" cy="11.5" r="1.5" />
          </svg>
        </button>
        <button type="button" title="Hide (Esc)" aria-label="Hide" @click="AppService.Hide()">
          <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4 4l8 8M12 4l-8 8" /></svg>
        </button>
      </nav>
    </header>
    <nav v-else class="us-tools">
      <button type="button" title="Show everything" aria-label="Show everything" @click="setCompact(false)">
        <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M3 4h10M3 8h10M3 12h10" /></svg>
      </button>
      <button type="button" title="Hide (Esc)" aria-label="Hide" @click="AppService.Hide()">
        <svg viewBox="0 0 16 16" aria-hidden="true"><path d="M4 4l8 8M12 4l-8 8" /></svg>
      </button>
    </nav>

    <div class="us-body">
      <div ref="content">
        <SettingsView
          v-if="view === 'settings' && settings"
          :settings="settings"
          :error="settingsError"
          @save="saveSettings"
          @cancel="view = 'usage'"
          @quit="AppService.Quit()"
        />
        <CompactView v-else-if="compact" :reports="reports" :now="now" :dates="appearance.dates" />
        <div v-else-if="reports.length" class="us-sheet">
          <ProviderPanel v-for="r in reports" :key="r.id" :report="r" :now="now" :dates="appearance.dates" @open="AppService.OpenURL" />
        </div>
        <p v-else-if="snapshot?.checked" class="us-empty">
          Neither Claude Code nor OpenCode was found. Install and sign in to one of them; it shows up here by itself.
        </p>
        <p v-else class="us-empty">Reading your limits</p>
      </div>
    </div>
  </div>
</template>
