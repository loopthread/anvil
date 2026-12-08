<script setup lang="ts">
import { nextTick, onMounted, onUnmounted, ref } from "vue";
import { useConfirmState } from "../lib/confirm";
import { trapTab } from "../lib/focus";
import Icon from "./Icon.vue";

withDefaults(defineProps<{ title: string; wide?: boolean }>(), { wide: false });
const emit = defineEmits<{ close: [] }>();
const confirmState = useConfirmState();
const root = ref<HTMLElement | null>(null);
let previousFocus: HTMLElement | null = null;

function onKey(e: KeyboardEvent) {
  // A confirm dialog layered above the modal handles its own Escape and focus.
  if (confirmState.open) return;
  if (e.key === "Escape") emit("close");
  trapTab(e, root.value);
}

onMounted(async () => {
  document.addEventListener("keydown", onKey);
  previousFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null;
  await nextTick();
  const autofocus = root.value?.querySelector<HTMLElement>("[autofocus]");
  const field = root.value?.querySelector<HTMLElement>("input, select, textarea");
  (autofocus ?? field ?? root.value)?.focus();
});

onUnmounted(() => {
  document.removeEventListener("keydown", onKey);
  previousFocus?.focus();
});
</script>

<template>
  <Teleport to="body">
    <Transition name="fade" appear>
      <div class="overlay" @click.self="emit('close')">
        <div
          ref="root"
          class="modal card"
          :class="{ wide }"
          role="dialog"
          aria-modal="true"
          :aria-label="title"
          tabindex="-1"
        >
          <header class="modal-head">
            <h2>{{ title }}</h2>
            <button class="btn ghost icon" aria-label="Close" @click="emit('close')">
              <Icon name="x" :size="16" />
            </button>
          </header>
          <div class="modal-body">
            <slot />
          </div>
          <footer v-if="$slots.footer" class="modal-foot">
            <slot name="footer" />
          </footer>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>

<style scoped>
.modal {
  width: 100%;
  max-width: 460px;
  max-height: min(86vh, 720px);
  display: flex;
  flex-direction: column;
  box-shadow: 0 24px 60px rgba(0, 0, 0, 0.55);
  outline: none;
}
.modal.wide {
  max-width: 640px;
}
.modal-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.75rem;
  padding: 0.9rem 1.1rem;
  border-bottom: 1px solid var(--border);
}
.modal-head h2 {
  font-size: 0.98rem;
  font-weight: 600;
}
.modal-body {
  padding: 1.1rem;
  overflow: auto;
}
.modal-foot {
  display: flex;
  justify-content: flex-end;
  gap: 0.5rem;
  padding: 0.85rem 1.1rem;
  border-top: 1px solid var(--border);
}
</style>
