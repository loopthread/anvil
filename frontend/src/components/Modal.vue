<script setup lang="ts">
import { onMounted, onUnmounted } from "vue";
import { useConfirmState } from "../lib/confirm";
import Icon from "./Icon.vue";

withDefaults(defineProps<{ title: string; wide?: boolean }>(), { wide: false });
const emit = defineEmits<{ close: [] }>();
const confirmState = useConfirmState();

function onKey(e: KeyboardEvent) {
  // A confirm dialog layered above the modal handles its own Escape.
  if (e.key === "Escape" && !confirmState.open) emit("close");
}

onMounted(() => document.addEventListener("keydown", onKey));
onUnmounted(() => document.removeEventListener("keydown", onKey));
</script>

<template>
  <Teleport to="body">
    <div class="overlay" @click.self="emit('close')">
      <div class="modal card" :class="{ wide }" role="dialog" aria-modal="true">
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
