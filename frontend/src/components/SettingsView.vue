<script setup lang="ts">
import { ref, watch } from "vue";
import type { Settings } from "../../bindings/usage-stats/internal/config/models";

const props = defineProps<{ settings: Settings; error: string }>();
const emit = defineEmits<{ save: [settings: Settings]; cancel: []; quit: [] }>();

const draft = ref<Settings>({ ...props.settings });

// A setting changed elsewhere (the tray menu) while the form is open shows
// up here, so saving the form doesn't undo it.
watch(
  () => props.settings,
  (next, prev) => {
    for (const key of Object.keys(next) as (keyof Settings)[]) {
      if (next[key] !== prev[key]) (draft.value as Record<string, unknown>)[key] = next[key];
    }
  },
);

function save() {
  // The app clamps the value to its range.
  draft.value.refreshMinutes = Math.round(Number(draft.value.refreshMinutes));
  emit("save", draft.value);
}
</script>

<template>
  <form class="us-settings" @submit.prevent="save">
    <h2>Settings</h2>

    <label class="us-field">
      <span>Refresh every</span>
      <span class="us-number"><input v-model.number="draft.refreshMinutes" type="number" min="1" max="60" step="1" required /> min</span>
    </label>
    <label class="us-field">
      <span>Compact</span>
      <input v-model="draft.compact" class="us-switch" type="checkbox" />
    </label>
    <label class="us-field">
      <span>Always on top</span>
      <input v-model="draft.alwaysOnTop" class="us-switch" type="checkbox" />
    </label>
    <label class="us-field">
      <span>
        All desktops
        <small>Off keeps it on the desktop where you open it</small>
      </span>
      <input v-model="draft.allDesktops" class="us-switch" type="checkbox" />
    </label>

    <p v-if="error" class="us-error">{{ error }}</p>

    <div class="us-actions">
      <button type="submit" class="us-primary">Save</button>
      <button type="button" @click="emit('cancel')">Cancel</button>
    </div>
    <button type="button" class="us-quit" @click="emit('quit')">Quit Usage Stats</button>
  </form>
</template>
