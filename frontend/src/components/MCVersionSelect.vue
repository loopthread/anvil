<script setup lang="ts">
import { computed, ref, watch } from "vue";
import { useInstanceStore } from "../lib/store";

const props = defineProps<{ modelValue: string; disabled?: boolean }>();
const emit = defineEmits<{ "update:modelValue": [value: string] }>();

const store = useInstanceStore();
type Kind = "release" | "snapshot";
const kind = ref<Kind>("release");

const releases = computed(() => store.mcVersions);
const snapshots = computed(() => store.mcSnapshots);
const hasList = computed(() => releases.value.length > 0 || snapshots.value.length > 0);
const options = computed(() => (kind.value === "release" ? releases.value : snapshots.value));

// Last pick per kind, so flipping to snapshots and back keeps the choice.
const remembered: Record<Kind, string> = { release: "", snapshot: "" };

// Follow the value when it comes from outside (a saved default, a detected
// pack version) so the switch reflects what is actually selected.
function syncKind(value: string) {
  if (!value) return;
  if (releases.value.includes(value)) {
    kind.value = "release";
    remembered.release = value;
  } else if (snapshots.value.includes(value)) {
    kind.value = "snapshot";
    remembered.snapshot = value;
  }
}

watch(() => props.modelValue, syncKind, { immediate: true });
watch([releases, snapshots], () => syncKind(props.modelValue));

function setKind(next: Kind) {
  if (kind.value === next) return;
  const current = props.modelValue;
  const currentList = kind.value === "release" ? releases.value : snapshots.value;
  if (current && currentList.includes(current)) remembered[kind.value] = current;
  kind.value = next;
  const list = next === "release" ? releases.value : snapshots.value;
  const keep = remembered[next];
  emit("update:modelValue", keep && list.includes(keep) ? keep : (list[0] ?? ""));
}

function onSelect(e: Event) {
  emit("update:modelValue", (e.target as HTMLSelectElement).value);
}

function onInput(e: Event) {
  emit("update:modelValue", (e.target as HTMLInputElement).value);
}
</script>

<template>
  <div class="mc-version">
    <div class="kind-switch" role="group" aria-label="Version type">
      <button
        type="button"
        :aria-pressed="kind === 'release'"
        :class="{ active: kind === 'release' }"
        :disabled="disabled"
        @click="setKind('release')"
      >
        Release
      </button>
      <button
        type="button"
        :aria-pressed="kind === 'snapshot'"
        :class="{ active: kind === 'snapshot' }"
        :disabled="disabled"
        @click="setKind('snapshot')"
      >
        Snapshot
      </button>
    </div>

    <select
      v-if="hasList"
      :value="modelValue"
      :disabled="disabled || !options.length"
      aria-label="Minecraft version"
      @change="onSelect"
    >
      <option v-if="!modelValue" value="">Latest release</option>
      <option v-if="modelValue && !options.includes(modelValue)" :value="modelValue">
        {{ modelValue }} (current)
      </option>
      <option v-for="v in options" :key="v" :value="v">{{ v }}</option>
    </select>
    <input
      v-else
      :value="modelValue"
      :disabled="disabled"
      placeholder="e.g. 26.3"
      aria-label="Minecraft version"
      @input="onInput"
    />

    <span v-if="store.mcVersionsError" class="tiny danger-text">
      Couldn't load Mojang's version list. Type the version manually.
    </span>
    <span v-else-if="!hasList && store.mcVersionsLoading" class="tiny muted">
      Loading versions…
    </span>
    <span v-else-if="hasList && !options.length" class="tiny muted">
      No {{ kind }} versions available.
    </span>
  </div>
</template>

<style scoped>
.mc-version {
  display: flex;
  flex-direction: column;
  gap: 0.35rem;
  min-width: 0;
}
.kind-switch {
  display: inline-flex;
  align-self: flex-start;
  gap: 0.15rem;
  padding: 0.15rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: 8px;
}
.kind-switch button {
  padding: 0.18rem 0.6rem;
  background: transparent;
  border: none;
  border-radius: 6px;
  color: var(--muted);
  font-size: 0.72rem;
}
.kind-switch button:hover:not(:disabled) {
  color: var(--text-dim);
}
.kind-switch button.active {
  background: var(--panel-2);
  color: var(--text);
}
select {
  width: 100%;
}
</style>
