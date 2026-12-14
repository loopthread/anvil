<script setup lang="ts">
import { computed, getCurrentInstance } from "vue";

// The Anvil brand mark: the gold anvil from icons/icon.svg (canonical
// artwork) on its dark tile. Shared by the sidebar (App.vue) and the web
// login screen so the two can never drift onto different artwork again.
const props = withDefaults(defineProps<{ size?: number }>(), { size: 36 });

const gradientId = `brand-anvil-g-${getCurrentInstance()?.uid ?? 0}`;
const tileStyle = computed(() => ({
  width: `${props.size}px`,
  height: `${props.size}px`,
  borderRadius: `${Math.round(props.size * 0.25)}px`,
}));
</script>

<template>
  <div class="brand-mark" :style="tileStyle" aria-hidden="true">
    <svg class="mark" viewBox="89 150 292 218">
      <defs>
        <linearGradient
          :id="gradientId"
          x1="256"
          y1="150"
          x2="256"
          y2="368"
          gradientUnits="userSpaceOnUse"
        >
          <stop offset="0" stop-color="#f7ca76" />
          <stop offset=".42" stop-color="#edab45" />
          <stop offset=".78" stop-color="#d98d2e" />
          <stop offset="1" stop-color="#c07420" />
        </linearGradient>
      </defs>
      <path
        d="M93.21 174.85 C94.32 173.28 96.54 171.73 99.64 170.35 C124.96 159.1 155.48 150 186 150 L358 150 C372 150 380 158 380 172 L380 190 C380 204 372 210 358 210 L330 210 C318.91 210 311.24 220.25 310.14 236 C309.91 239.3 309.61 241.94 309.25 243.93 C306.12 261.29 305.19 278.65 305.83 296 C305.94 298.98 306.49 301.6 307.47 303.72 C313.91 317.72 328.05 325.02 340.33 330.41 C343.72 331.9 346.11 333.09 347.48 333.97 C354.94 338.77 358 345 358 352 L358 354 C358 362 350 368 340 368 L172 368 C162 368 154 362 154 354 L154 352 C154 345 157.06 338.77 164.52 333.97 C165.89 333.09 168.28 331.9 171.67 330.41 C183.95 325.02 198.09 317.72 204.53 303.72 C205.51 301.6 206.06 298.98 206.17 296 C206.81 278.65 205.88 261.29 202.75 243.93 C202.4 242 202.1 239.36 201.86 236 C200.8 221.43 193.68 211.57 177.99 210.17 C175.34 209.93 172.67 209.92 170.01 209.68 C145.41 207.54 126.78 202.21 103.82 195.17 C100.31 194.1 97.83 193.05 96.51 192.07 C90.76 187.8 89.4 180.25 93.21 174.85 Z"
        :fill="`url(#${gradientId})`"
      />
    </svg>
  </div>
</template>

<style scoped>
.brand-mark {
  display: flex;
  align-items: center;
  justify-content: center;
  flex: none;
  background: linear-gradient(180deg, #1a2130 0%, #0a0c11 100%);
  border: 1px solid rgba(244, 180, 85, 0.22);
  box-shadow:
    0 4px 14px rgba(232, 163, 61, 0.25),
    inset 0 1px 0 rgba(255, 255, 255, 0.06);
}
.mark {
  width: 69%;
  height: auto;
  filter: drop-shadow(0 0 5px rgba(244, 180, 85, 0.45));
}
</style>
