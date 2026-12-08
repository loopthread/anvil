<script setup lang="ts">
import { dismissToast, useToasts } from "../lib/toast";
import Icon from "./Icon.vue";

const state = useToasts();
</script>

<template>
  <div class="toast-host">
    <TransitionGroup name="toast">
      <div
        v-for="t in state.items"
        :key="t.id"
        class="toast"
        :class="t.kind"
        :role="t.kind === 'error' ? 'alert' : 'status'"
        @click="dismissToast(t.id)"
      >
        <Icon
          :name="t.kind === 'error' ? 'alert' : t.kind === 'success' ? 'check' : 'info'"
          :size="15"
        />
        <span class="toast-text">{{ t.text }}</span>
      </div>
    </TransitionGroup>
  </div>
</template>

<style scoped>
.toast-host {
  position: fixed;
  top: 4.2rem;
  right: 1rem;
  z-index: 1000;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 0.5rem;
  pointer-events: none;
}
.toast {
  display: flex;
  align-items: flex-start;
  gap: 0.5rem;
  min-width: 220px;
  max-width: min(380px, calc(100vw - 2rem));
  padding: 0.6rem 0.8rem;
  background: var(--panel-2);
  border: 1px solid var(--border-strong);
  border-radius: 9px;
  box-shadow: 0 12px 30px rgba(0, 0, 0, 0.45);
  color: var(--text);
  font-size: 0.82rem;
  pointer-events: auto;
  cursor: pointer;
}
.toast svg {
  flex: 0 0 auto;
  margin-top: 2px;
}
.toast-text {
  overflow-wrap: anywhere;
}
.toast.success {
  border-color: rgba(61, 220, 151, 0.4);
}
.toast.success svg {
  color: var(--success);
}
.toast.error {
  border-color: rgba(255, 107, 107, 0.45);
}
.toast.error svg {
  color: var(--danger);
}
.toast.info svg {
  color: var(--info);
}
.toast-enter-active,
.toast-leave-active {
  transition: opacity 0.2s ease, transform 0.2s ease;
}
.toast-enter-from,
.toast-leave-to {
  opacity: 0;
  transform: translateY(-8px);
}
.toast-move {
  transition: transform 0.2s ease;
}
</style>
