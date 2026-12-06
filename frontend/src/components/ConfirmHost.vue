<script setup lang="ts">
import { resolveConfirm, useConfirmState } from "../lib/confirm";

const state = useConfirmState();
</script>

<template>
  <Transition name="fade">
    <div v-if="state.open" class="overlay" @click.self="resolveConfirm(false)">
      <div class="dialog card" role="dialog" aria-modal="true">
        <h3>{{ state.title }}</h3>
        <p v-if="state.message">{{ state.message }}</p>
        <p v-if="state.detail" class="mono tiny detail">{{ state.detail }}</p>
        <label v-if="state.checkbox" class="check">
          <input v-model="state.checked" type="checkbox" />
          <span>{{ state.checkbox.label }}</span>
        </label>
        <div class="actions">
          <button class="btn ghost" @click="resolveConfirm(false)">
            {{ state.cancelLabel ?? "Cancel" }}
          </button>
          <button
            class="btn"
            :class="state.danger ? 'danger-solid' : 'primary'"
            @click="resolveConfirm(true)"
          >
            {{ state.confirmLabel ?? "Confirm" }}
          </button>
        </div>
      </div>
    </div>
  </Transition>
</template>

<style scoped>
.detail {
  padding: 0.4rem 0.55rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: 6px;
  overflow-wrap: anywhere;
}
</style>
