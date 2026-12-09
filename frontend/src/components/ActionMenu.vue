<script setup lang="ts">
import { nextTick, onBeforeUnmount, ref, watch } from "vue";
import type { MenuItem } from "../lib/menu";
import Icon from "./Icon.vue";

const props = withDefaults(
  defineProps<{
    items: MenuItem[];
    label?: string;
    icon?: string;
    size?: "sm" | "xs";
  }>(),
  { label: "More actions", icon: "more", size: "sm" },
);

const open = ref(false);
const root = ref<HTMLElement | null>(null);
const trigger = ref<HTMLButtonElement | null>(null);
const panel = ref<HTMLElement | null>(null);

function toggle() {
  open.value = !open.value;
  if (open.value) {
    nextTick(() => {
      panel.value?.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus();
    });
  }
}

function close(refocus = false) {
  if (!open.value) return;
  open.value = false;
  if (refocus) trigger.value?.focus();
}

function pick(item: MenuItem) {
  if (item.disabled) return;
  close(true);
  item.onSelect();
}

function onDocPointer(e: PointerEvent) {
  if (open.value && root.value && !root.value.contains(e.target as Node)) close();
}

function onPanelKey(e: KeyboardEvent) {
  if (e.key === "Escape") {
    e.preventDefault();
    close(true);
    return;
  }
  if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
  e.preventDefault();
  const buttons = Array.from(
    panel.value?.querySelectorAll<HTMLButtonElement>("button:not(:disabled)") ?? [],
  );
  if (!buttons.length) return;
  const idx = buttons.indexOf(document.activeElement as HTMLButtonElement);
  const next =
    e.key === "ArrowDown"
      ? buttons[(idx + 1) % buttons.length]
      : buttons[(idx - 1 + buttons.length) % buttons.length];
  next?.focus();
}

// Only listen while the menu is open: there can be many menus on a screen.
watch(open, (isOpen) => {
  if (isOpen) document.addEventListener("pointerdown", onDocPointer);
  else document.removeEventListener("pointerdown", onDocPointer);
});

onBeforeUnmount(() => document.removeEventListener("pointerdown", onDocPointer));
</script>

<template>
  <div ref="root" class="menu">
    <button
      ref="trigger"
      class="btn ghost icon menu-trigger"
      :class="props.size"
      :aria-label="props.label"
      aria-haspopup="menu"
      :aria-expanded="open"
      @click.stop="toggle"
    >
      <Icon :name="props.icon" :size="props.size === 'xs' ? 12 : 15" />
    </button>
    <Transition name="menu-pop">
      <div
        v-if="open"
        ref="panel"
        class="menu-panel card"
        role="menu"
        :aria-label="props.label"
        @keydown="onPanelKey"
      >
        <button
          v-for="item in props.items"
          :key="item.label"
          role="menuitem"
          class="menu-item"
          :class="{ danger: item.danger }"
          :title="item.title"
          :disabled="item.disabled"
          @click="pick(item)"
        >
          <Icon v-if="item.icon" :name="item.icon" :size="13" />
          <span>{{ item.label }}</span>
        </button>
      </div>
    </Transition>
  </div>
</template>

<style scoped>
.menu {
  position: relative;
  display: inline-flex;
}
.menu-trigger.xs {
  width: 24px;
  height: 24px;
  border-radius: 5px;
}
.menu-trigger[aria-expanded="true"] {
  background: var(--panel-3);
  border-color: var(--border-strong);
}
.menu-panel {
  position: absolute;
  top: calc(100% + 5px);
  right: 0;
  z-index: 60;
  min-width: 190px;
  padding: 0.3rem;
  background: var(--panel-2);
  border-color: var(--border-strong);
  box-shadow: 0 16px 38px rgba(0, 0, 0, 0.5);
}
.menu-item {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  width: 100%;
  padding: 0.45rem 0.55rem;
  background: transparent;
  border: none;
  border-radius: 6px;
  color: var(--text-dim);
  font-size: 0.8rem;
  text-align: left;
  white-space: nowrap;
}
.menu-item:hover:not(:disabled),
.menu-item:focus-visible {
  background: var(--panel-3);
  color: var(--text);
}
.menu-item:disabled {
  opacity: 0.45;
}
.menu-item.danger {
  color: var(--danger);
}
.menu-item.danger:hover:not(:disabled),
.menu-item.danger:focus-visible {
  background: rgba(255, 107, 107, 0.1);
  color: var(--danger);
}
.menu-item svg {
  flex: 0 0 auto;
  color: var(--muted);
}
.menu-item.danger svg {
  color: inherit;
}
.menu-pop-enter-active,
.menu-pop-leave-active {
  transition: opacity 0.12s ease, transform 0.12s ease;
}
.menu-pop-enter-from,
.menu-pop-leave-to {
  opacity: 0;
  transform: translateY(-4px);
}
</style>
