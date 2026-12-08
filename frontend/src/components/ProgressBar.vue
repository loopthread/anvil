<script setup lang="ts">
import { computed } from "vue";
import { formatBytes, formatEta } from "../lib/format";

const props = withDefaults(
  defineProps<{
    label?: string;
    detail?: string;
    value?: number;
    max?: number;
    unit?: string;
    step?: number;
    steps?: number;
    speed?: number;
    eta?: number;
    status?: "running" | "done" | "error" | "canceled";
    cancelable?: boolean;
    canceling?: boolean;
    compact?: boolean;
  }>(),
  {
    value: 0,
    max: 0,
    step: 0,
    steps: 0,
    speed: 0,
    eta: 0,
    status: "running",
    cancelable: false,
    canceling: false,
    compact: false,
  },
);

defineEmits<{ cancel: [] }>();

const pct = computed<number | null>(() => {
  if (props.status === "done") return 100;
  if (props.max > 0) return Math.max(0, Math.min(100, (props.value / props.max) * 100));
  return null;
});
const rounded = computed(() => (pct.value == null ? null : Math.round(pct.value)));
const indeterminate = computed(() => pct.value == null && props.status === "running");
const fillStyle = computed(() => {
  if (pct.value != null) return { width: pct.value + "%" };
  if (indeterminate.value) return undefined; // the sliding animation owns the width
  // A failed or cancelled task with no totals still deserves a visible bar.
  if (props.status === "error" || props.status === "canceled") return { width: "100%" };
  return { width: "0%" };
});
const stepPct = computed(() =>
  props.steps > 0 ? Math.max(0, Math.min(100, (props.step / props.steps) * 100)) : null,
);

const measure = computed(() => {
  if (props.max <= 0 && props.value <= 0) return "";
  if (props.unit === "bytes") {
    return props.max > 0
      ? `${formatBytes(props.value)} / ${formatBytes(props.max)}`
      : formatBytes(props.value);
  }
  if (props.max > 0) {
    const suffix = props.unit === "files" ? " files" : "";
    return `${props.value} / ${props.max}${suffix}`;
  }
  return `${props.value}`;
});

const rate = computed(() =>
  props.speed > 0 && props.unit === "bytes" ? `${formatBytes(props.speed)}/s` : "",
);
const remaining = computed(() => (props.eta > 0 ? formatEta(props.eta) : ""));
</script>

<template>
  <div class="pg" :class="[status, { compact }]">
    <div v-if="label || rounded != null" class="pg-head">
      <span v-if="label" class="pg-label truncate">{{ label }}</span>
      <span v-if="rounded != null" class="pg-pct">{{ rounded }}%</span>
      <span v-else-if="status === 'done'" class="pg-pct done">Done</span>
    </div>

    <div
      class="pg-track"
      role="progressbar"
      aria-valuemin="0"
      aria-valuemax="100"
      :aria-valuenow="rounded ?? undefined"
      :aria-label="label ?? 'Progress'"
    >
      <div
        class="pg-fill"
        :class="{ moving: indeterminate }"
        :style="fillStyle"
      />
    </div>

    <div v-if="detail || measure || rate || remaining || cancelable || canceling" class="pg-foot">
      <span v-if="detail" class="pg-detail truncate" :title="detail">{{ detail }}</span>
      <span v-if="measure || rate || remaining" class="pg-meta">
        <template v-if="measure">{{ measure }}</template>
        <template v-if="rate"> · {{ rate }}</template>
        <template v-if="remaining"> · {{ remaining }}</template>
      </span>
      <button
        v-if="cancelable && !canceling && status === 'running'"
        class="btn xs ghost pg-cancel"
        @click="$emit('cancel')"
      >
        Cancel
      </button>
      <span v-else-if="canceling && status === 'running'" class="pg-canceling">Cancelling…</span>
    </div>

    <div
      v-if="stepPct != null"
      class="pg-steps"
      role="progressbar"
      aria-label="Overall steps"
      :aria-valuenow="step"
      aria-valuemin="0"
      :aria-valuemax="steps"
      :title="`${step} of ${steps}`"
    >
      <div class="pg-steps-fill" :style="{ width: stepPct + '%' }" />
    </div>
  </div>
</template>

<style scoped>
.pg {
  display: flex;
  flex-direction: column;
  gap: 0.32rem;
  min-width: 0;
  padding: 0.55rem 0.65rem;
  background: var(--panel-2);
  border: 1px solid var(--border);
  border-radius: 9px;
}
.pg.compact {
  padding: 0.25rem 0.35rem 0.35rem;
  background: transparent;
  border-color: transparent;
  gap: 0.26rem;
}
.pg-head {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  min-width: 0;
}
.pg-label {
  flex: 1;
  min-width: 0;
  color: var(--text-dim);
  font-size: 0.78rem;
  font-weight: 550;
}
.pg-pct {
  color: var(--primary);
  font-size: 0.72rem;
  font-weight: 650;
  font-variant-numeric: tabular-nums;
}
.pg-pct.done {
  color: var(--success);
}
.pg-track {
  position: relative;
  height: 6px;
  border-radius: 999px;
  background: var(--bg-soft);
  border: 1px solid var(--border);
  overflow: hidden;
}
.pg-fill {
  height: 100%;
  border-radius: inherit;
  background: linear-gradient(90deg, #c8852c, var(--primary-strong));
  box-shadow: 0 0 10px rgba(232, 163, 61, 0.35);
  transition: width 0.2s ease;
}
.pg-fill.moving {
  width: 38%;
  animation: pg-slide 1.25s ease-in-out infinite;
}
@keyframes pg-slide {
  from {
    transform: translateX(-110%);
  }
  to {
    transform: translateX(280%);
  }
}
.pg.done .pg-fill {
  background: linear-gradient(90deg, #2c9e71, var(--success));
  box-shadow: 0 0 10px rgba(61, 220, 151, 0.3);
}
.pg.error .pg-fill {
  background: var(--danger);
  box-shadow: none;
}
.pg.canceled .pg-fill {
  background: var(--muted);
  box-shadow: none;
}
.pg-foot {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  min-width: 0;
  color: var(--muted);
  font-size: 0.7rem;
  font-variant-numeric: tabular-nums;
}
.pg-detail {
  flex: 1;
  min-width: 0;
}
.pg.error .pg-detail {
  color: var(--danger);
}
.pg-meta {
  white-space: nowrap;
}
.pg-cancel {
  flex: 0 0 auto;
}
.pg-canceling {
  flex: 0 0 auto;
  color: var(--primary);
}
.pg-steps {
  height: 3px;
  border-radius: 999px;
  background: var(--bg-soft);
  overflow: hidden;
}
.pg-steps-fill {
  height: 100%;
  background: var(--info);
  opacity: 0.65;
  transition: width 0.2s ease;
}
</style>
