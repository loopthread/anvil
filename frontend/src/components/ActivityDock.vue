<script setup lang="ts">
import { computed, ref } from "vue";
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
const collapsed = ref(false);

const active = computed(() => activeTasks());
const finished = computed(() => finishedTasks());
const shown = computed(() => [...active.value, ...finished.value].slice(0, 4));
const count = computed(() => Object.keys(state.tasks).length);
const hidden = computed(() => Math.max(0, active.value.length + finished.value.length - shown.value.length));
</script>

<template>
  <div v-if="count" class="dock">
    <Transition name="dock" appear>
      <div v-if="!collapsed" class="dock-card card">
        <header class="dock-head">
          <span class="dock-title">
            <span v-if="active.length" class="pulse" />
            Activity
          </span>
          <span class="dock-count tiny">{{ active.length ? `${active.length} running` : "finished" }}</span>
          <button
            v-if="finished.length"
            class="btn xs ghost"
            title="Clear finished operations"
            @click="clearFinished"
          >
            Clear
          </button>
          <button class="btn xs ghost icon" aria-label="Collapse activity" @click="collapsed = true">
            <Icon name="chevron" :size="12" />
          </button>
        </header>
        <div class="dock-list">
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
      <button v-else class="dock-pill" @click="collapsed = false">
        <span v-if="active.length" class="spinner" />
        <Icon v-else name="check" :size="12" />
        {{ active.length ? `${active.length} running` : "Activity" }}
      </button>
    </Transition>
  </div>
</template>

<style scoped>
.dock {
  position: fixed;
  right: 1rem;
  bottom: 1rem;
  z-index: 800;
  display: flex;
  justify-content: flex-end;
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
.dock-head .btn.icon svg {
  transform: rotate(90deg);
}
.dock-title {
  display: inline-flex;
  align-items: center;
  gap: 0.4rem;
  font-size: 0.78rem;
  font-weight: 650;
  color: var(--text-dim);
}
.dock-count {
  flex: 1;
  color: var(--muted);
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
.dock-pill {
  display: inline-flex;
  align-items: center;
  gap: 0.45rem;
  padding: 0.4rem 0.75rem;
  background: var(--panel-2);
  border: 1px solid var(--border-strong);
  border-radius: 999px;
  color: var(--text-dim);
  font-size: 0.78rem;
  font-weight: 550;
  cursor: pointer;
  box-shadow: 0 10px 26px rgba(0, 0, 0, 0.45);
  pointer-events: auto;
}
.dock-pill:hover {
  background: var(--panel-3);
  color: var(--text);
}
.pulse {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--primary);
  box-shadow: 0 0 0 0 rgba(232, 163, 61, 0.5);
  animation: pulse 1.6s ease-out infinite;
}
@keyframes pulse {
  70% {
    box-shadow: 0 0 0 6px rgba(232, 163, 61, 0);
  }
  100% {
    box-shadow: 0 0 0 0 rgba(232, 163, 61, 0);
  }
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
