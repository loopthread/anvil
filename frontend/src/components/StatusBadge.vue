<script setup lang="ts">
withDefaults(defineProps<{ running?: boolean; label?: string }>(), { running: false });
</script>

<template>
  <span class="badge" :class="running ? 'on' : 'off'">
    <span class="dot" />
    {{ label ?? (running ? "Running" : "Stopped") }}
  </span>
</template>
