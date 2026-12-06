<script setup lang="ts">
import { computed } from "vue";
import { cancelTask, taskFor, taskStatus } from "../lib/progress";
import ProgressBar from "./ProgressBar.vue";

const props = defineProps<{
  kinds: string | string[];
  instanceId?: string;
  compact?: boolean;
}>();

const task = computed(() => taskFor(props.kinds, props.instanceId));
const status = computed(() => (task.value ? taskStatus(task.value) : "running"));
const detail = computed(() => {
  const t = task.value;
  if (!t) return "";
  return t.phase === "error" ? (t.error ?? t.detail) : t.detail;
});
</script>

<template>
  <ProgressBar
    v-if="task"
    :label="task.title"
    :detail="detail"
    :value="task.current"
    :max="task.total"
    :unit="task.unit"
    :step="task.step"
    :steps="task.steps"
    :speed="task.speed"
    :eta="task.eta"
    :status="status"
    :cancelable="task.cancelable"
    :canceling="task.canceling"
    :compact="compact"
    @cancel="cancelTask(task.taskId)"
  />
</template>
