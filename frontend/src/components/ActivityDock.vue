<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from "vue";
import {
  activeTasks,
  cancelTask,
  clearFinished,
  dismissTask,
  finishedTasks,
  taskIcon,
  taskStatus,
  useProgress,
} from "../lib/progress";
import Icon from "./Icon.vue";
import ProgressBar from "./ProgressBar.vue";

const state = useProgress();
const open = ref(false);
const root = ref<HTMLElement | null>(null);

const active = computed(() => activeTasks());
const finished = computed(() => finishedTasks());
const shown = computed(() => [...active.value, ...finished.value].slice(0, 6));
const count = computed(() => active.value.length + finished.value.length);
const hidden = computed(() => Math.max(0, active.value.length + finished.value.length - shown.value.length));

function toggle() {
  open.value = !open.value;
}

function onDocPointer(e: PointerEvent) {
  if (open.value && root.value && !root.value.contains(e.target as Node)) open.value = false;
}

function onKey(e: KeyboardEvent) {
  if (e.key === "Escape") open.value = false;
}

watch(open, (isOpen) => {
  if (isOpen) {
    document.addEventListener("pointerdown", onDocPointer);
    document.addEventListener("keydown", onKey);
  } else {
    document.removeEventListener("pointerdown", onDocPointer);
    document.removeEventListener("keydown", onKey);
  }
});

onBeforeUnmount(() => {
  document.removeEventListener("pointerdown", onDocPointer);
  document.removeEventListener("keydown", onKey);
});
</script>

<template>
  <div ref="root" class="dock">
    <Transition name="dock">
      <div v-if="open" id="activity-panel" class="dock-card card" role="region" aria-label="Activity">
        <header class="dock-head">
          <span class="dock-title">Activity</span>
          <span class="dock-count tiny">
            {{ active.length ? `${active.length} running` : count ? "finished" : "idle" }}
          </span>
          <button
            v-if="finished.length"
            class="btn xs ghost"
            title="Clear finished operations"
            @click="clearFinished"
          >
            Clear
          </button>
          <button class="btn xs ghost icon" aria-label="Close activity" @click="open = false">
            <Icon name="x" :size="11" />
          </button>
        </header>

        <div v-if="!count" class="dock-empty">
          <Icon name="activity" :size="18" />
          <span>Nothing running.</span>
          <span class="muted small">Long operations appear here with their progress.</span>
        </div>

        <div v-else class="dock-list">
          <div v-for="t in shown" :key="t.taskId" class="dock-item">
            <div class="dock-item-head">
              <Icon :name="taskIcon(t.kind)" :size="12" />
              <span class="truncate grow">{{ t.title }}</span>
              <button
                v-if="taskStatus(t) !== 'running'"
                class="btn xs ghost icon"
                aria-label="Dismiss"
                @click="dismissTask(t.taskId)"
              >
                <Icon name="x" :size="10" />
              </button>
            </div>
            <ProgressBar
              compact
              :detail="t.phase === 'error' ? (t.error ?? t.detail) : t.detail"
              :value="t.current"
              :max="t.total"
              :unit="t.unit"
              :step="t.step"
              :steps="t.steps"
              :speed="t.speed"
              :eta="t.eta"
              :status="taskStatus(t)"
              :cancelable="t.cancelable"
              :canceling="t.canceling"
              @cancel="cancelTask(t.taskId)"
            />
          </div>
          <div v-if="hidden > 0" class="tiny muted dock-more">+{{ hidden }} more…</div>
        </div>
      </div>
    </Transition>

    <button
      class="dock-fab"
      :class="{ busy: active.length > 0 }"
      :aria-expanded="open"
      aria-controls="activity-panel"
      :aria-label="active.length ? `Activity: ${active.length} running` : 'Activity'"
      @click="toggle"
    >
      <Icon name="activity" :size="16" />
      <span v-if="active.length" class="dock-badge">{{ active.length }}</span>
      <span v-else-if="finished.length" class="dock-dot" />
    </button>
  </div>
</template>

<style scoped>
.dock {
  position: fixed;
  right: 1rem;
  bottom: 1rem;
  z-index: 800;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 0.55rem;
  pointer-events: none;
}
.dock-card {
  width: min(370px, calc(100vw - 2rem));
  max-height: min(60vh, 460px);
  display: flex;
  flex-direction: column;
  padding: 0.6rem;
  background: color-mix(in srgb, var(--panel) 92%, transparent);
  backdrop-filter: blur(8px);
  box-shadow: 0 18px 44px rgba(0, 0, 0, 0.5);
  pointer-events: auto;
}
.dock-head {
  display: flex;
  align-items: center;
  gap: 0.45rem;
  padding: 0 0.15rem 0.45rem;
}
.dock-title {
  font-size: 0.78rem;
  font-weight: 650;
  color: var(--text-dim);
}
.dock-count {
  flex: 1;
  color: var(--muted);
}
.dock-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 0.25rem;
  padding: 1.3rem 0.8rem 1.1rem;
  color: var(--text-dim);
  text-align: center;
}
.dock-empty svg {
  color: var(--muted);
  margin-bottom: 0.2rem;
}
.dock-list {
  display: flex;
  flex-direction: column;
  gap: 0.4rem;
  overflow: auto;
  min-height: 0;
}
.dock-item {
  padding: 0.4rem 0.45rem 0.35rem;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 9px;
}
.dock-item-head {
  display: flex;
  align-items: center;
  gap: 0.4rem;
  min-width: 0;
  padding-bottom: 0.2rem;
  color: var(--text-dim);
  font-size: 0.75rem;
  font-weight: 550;
}
.dock-item-head svg {
  flex: 0 0 auto;
  color: var(--muted);
}
.dock-more {
  padding: 0.1rem 0.3rem 0.25rem;
}
.dock-fab {
  position: relative;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  padding: 0;
  background: var(--panel-2);
  border: 1px solid var(--border-strong);
  border-radius: 999px;
  color: var(--muted);
  box-shadow: 0 10px 26px rgba(0, 0, 0, 0.45);
  pointer-events: auto;
  transition: background 0.15s, color 0.15s, border-color 0.15s;
}
.dock-fab:hover,
.dock-fab[aria-expanded="true"] {
  background: var(--panel-3);
  color: var(--text);
}
.dock-fab.busy {
  color: var(--primary);
  border-color: rgba(232, 163, 61, 0.4);
}
.dock-badge {
  position: absolute;
  top: -4px;
  right: -4px;
  min-width: 15px;
  height: 15px;
  padding: 0 3px;
  border-radius: 999px;
  background: var(--primary);
  color: var(--primary-ink);
  font-size: 0.62rem;
  font-weight: 700;
  line-height: 15px;
  text-align: center;
  font-variant-numeric: tabular-nums;
}
.dock-dot {
  position: absolute;
  top: 0;
  right: 0;
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--info);
}
.dock-enter-active,
.dock-leave-active {
  transition: opacity 0.18s ease, transform 0.18s ease;
}
.dock-enter-from,
.dock-leave-to {
  opacity: 0;
  transform: translateY(10px);
}
</style>
