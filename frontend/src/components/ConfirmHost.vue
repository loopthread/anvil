<script setup lang="ts">
import { nextTick, ref, watch } from "vue";
import { resolveConfirm, useConfirmState } from "../lib/confirm";
import { trapTab } from "../lib/focus";

const state = useConfirmState();
const dialog = ref<HTMLElement | null>(null);
const confirmBtn = ref<HTMLButtonElement | null>(null);
const cancelBtn = ref<HTMLButtonElement | null>(null);

function onKey(e: KeyboardEvent) {
  trapTab(e, dialog.value);
}

// Focus the safe choice for destructive prompts, the primary one otherwise.
watch(
  () => state.open,
  async (open) => {
    if (!open) return;
    await nextTick();
    (state.danger ? cancelBtn.value : confirmBtn.value)?.focus();
  },
);
</script>

<template>
  <Transition name="fade">
    <div v-if="state.open" class="overlay" @click.self="resolveConfirm(false)">
      <div
        ref="dialog"
        class="dialog card"
        role="alertdialog"
        aria-modal="true"
        :aria-label="state.title"
        tabindex="-1"
        @keydown="onKey"
      >
        <h3>{{ state.title }}</h3>
        <p v-if="state.message">{{ state.message }}</p>
        <p v-if="state.detail" class="mono tiny detail">{{ state.detail }}</p>
        <label v-if="state.checkbox" class="check">
          <input v-model="state.checked" type="checkbox" />
          <span>{{ state.checkbox.label }}</span>
        </label>
        <div class="actions">
          <button ref="cancelBtn" class="btn ghost" @click="resolveConfirm(false)">
            {{ state.cancelLabel ?? "Cancel" }}
          </button>
          <button
            ref="confirmBtn"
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
/* Always above the modal that may have opened this prompt. */
.overlay {
  z-index: 950;
}
.detail {
  padding: 0.4rem 0.55rem;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  border-radius: 6px;
  overflow-wrap: anywhere;
}
</style>
