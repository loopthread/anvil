<script setup lang="ts">
import { onMounted, ref } from "vue";
import { ListInstances } from "../bindings/codeberg.org/loopthread/anvil/internal/gui/services/instanceservice";
import type { Instance } from "../bindings/codeberg.org/loopthread/anvil/internal/core/instance/models";

const instances = ref<Instance[]>([]);
const loading = ref(true);
const error = ref("");

onMounted(async () => {
  try {
    instances.value = (await ListInstances()) ?? [];
  } catch (e) {
    error.value = String(e);
  } finally {
    loading.value = false;
  }
});
</script>

<template>
  <main class="layout">
    <header>
      <h1>Anvil</h1>
      <p>Minecraft server manager</p>
    </header>
    <section>
      <h2>Instances</h2>
      <p v-if="loading">Loading…</p>
      <p v-else-if="error" class="error">{{ error }}</p>
      <ul v-else>
        <li v-for="i in instances" :key="i.ID">
          {{ i.Name }} — {{ i.MCVersion }} ({{ i.Loader }})
        </li>
        <li v-if="instances.length === 0">No instances yet.</li>
      </ul>
    </section>
  </main>
</template>

<style scoped>
.layout {
  max-width: 960px;
  margin: 0 auto;
  padding: 2rem;
  color: #e6e6e6;
}
h1 { margin: 0; }
.error { color: #ff6b6b; }
ul { list-style: none; padding: 0; }
li { padding: 0.5rem 0; border-bottom: 1px solid #333; }
</style>
