<script setup lang="ts">
import { computed, onMounted, ref } from "vue";
import { JavaService, errorMessage } from "../lib/api";
import type { JavaRuntime } from "../lib/api";
import { confirmAction } from "../lib/confirm";
import { toast } from "../lib/toast";
import { checkJavaUpdates, useJavaUpdates } from "../lib/javaUpdates";
import Icon from "../components/Icon.vue";
import TaskProgress from "../components/TaskProgress.vue";

const javaUpdates = useJavaUpdates();

const runtimes = ref<JavaRuntime[]>([]);
const loading = ref(true);
const major = ref(21);
const installing = ref(false);
const removing = ref("");
const updating = ref("");
const error = ref("");

const majors = [8, 11, 17, 21, 25];

const installedMajors = computed(() => new Set(runtimes.value.map((r) => r.Major)));
const selectedInstalled = computed(() => installedMajors.value.has(major.value));

function updateFor(rt: JavaRuntime) {
  return javaUpdates.byMajor[rt.Major];
}

async function load() {
  loading.value = true;
  error.value = "";
  try {
    runtimes.value = (await JavaService.List()) ?? [];
  } catch (e) {
    error.value = errorMessage(e);
  } finally {
    loading.value = false;
  }
}

async function install() {
  installing.value = true;
  error.value = "";
  try {
    const rt = await JavaService.Install(major.value);
    toast(`Installed Java ${rt.Major} (${rt.Vendor})`, "success");
    await load();
    await checkJavaUpdates(true);
  } catch (e) {
    error.value = errorMessage(e);
    toast(error.value, "error");
  } finally {
    installing.value = false;
  }
}

async function remove(rt: JavaRuntime) {
  const r = await confirmAction({
    title: `Remove Java ${rt.Major}?`,
    message: "Instances using this runtime will need another one before they can start.",
    detail: rt.Path,
    confirmLabel: "Remove",
    danger: true,
  });
  if (!r.ok) return;
  removing.value = rt.ID;
  try {
    await JavaService.Remove(rt.ID);
    toast("Runtime removed", "success");
    await load();
    await checkJavaUpdates(true);
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    removing.value = "";
  }
}

async function update(rt: JavaRuntime) {
  updating.value = rt.ID;
  try {
    const [result, changed] = await JavaService.Update(rt.Major);
    if (changed) {
      toast(`Java ${result.Major} updated to ${result.Version}`, "success");
    } else {
      toast(`Java ${result.Major} ${result.Version} is already up to date`, "info");
    }
    await load();
    await checkJavaUpdates(true);
  } catch (e) {
    toast(errorMessage(e), "error");
  } finally {
    updating.value = "";
  }
}

onMounted(() => {
  void load();
  void checkJavaUpdates();
});
</script>

<template>
  <div class="java">
    <div class="card card-pad intro">
      <div class="row intro-head">
        <span class="coffee"><Icon name="coffee" :size="18" /></span>
        <div>
          <h2>Java runtimes</h2>
          <p class="muted small">
            Anvil downloads and manages its own Eclipse Temurin runtimes, so Minecraft
            servers never depend on the Java installed on your machine.
          </p>
        </div>
      </div>
      <div class="install-row">
        <label class="field">
          <span>Java major version</span>
          <select v-model.number="major" :disabled="installing">
            <option v-for="m in majors" :key="m" :value="m">
              Java {{ m }}{{ installedMajors.has(m) ? " (installed)" : "" }}
            </option>
          </select>
        </label>
        <button
          class="btn primary"
          :disabled="installing || selectedInstalled || !!updating || !!removing"
          @click="install"
        >
          <span v-if="installing" class="spinner" />
          <Icon v-else-if="selectedInstalled" name="check" :size="13" />
          <Icon v-else name="download" :size="13" />
          {{
            installing
              ? `Downloading Java ${major}…`
              : selectedInstalled
                ? "Already installed"
                : "Install runtime"
          }}
        </button>
      </div>
      <TaskProgress kinds="java-install" />
      <p v-if="installing" class="hint small">
        Downloading from Adoptium. This can take a few minutes on slow connections.
      </p>
      <p v-else-if="selectedInstalled" class="hint small">
        Java {{ major }} is already installed. Use Update on the runtime below to check for a
        newer patch release.
      </p>
      <div v-if="error" class="error-box">{{ error }}</div>
    </div>

    <div class="list-head">
      <h2>Installed</h2>
      <button class="btn ghost icon" :disabled="loading" aria-label="Refresh" @click="load">
        <Icon name="refresh" :size="14" />
      </button>
    </div>

    <TaskProgress kinds="java-remove" />

    <div v-if="loading && !runtimes.length" class="muted small loading">
      <span class="spinner" /> Scanning runtimes…
    </div>

    <div v-else-if="runtimes.length" class="runtime-list">
      <div v-for="rt in runtimes" :key="rt.ID" class="runtime card">
        <div class="runtime-main">
          <span class="java-badge">Java {{ rt.Major || "?" }}</span>
          <div class="runtime-info">
            <div class="row wrap version-row">
              <strong>{{ rt.Vendor }} {{ rt.Version }}</strong>
              <span
                v-if="updateFor(rt)?.Available"
                class="badge warn tiny"
                :title="`Latest Temurin release: ${updateFor(rt)?.Latest}`"
              >
                Update available
              </span>
            </div>
            <span class="mono tiny muted path" :title="rt.Path">{{ rt.Path }}</span>
            <span class="tiny muted">{{ rt.Arch }} · {{ rt.ID }}</span>
          </div>
        </div>
        <div class="row wrap">
          <button
            class="btn xs"
            :class="{ primary: updateFor(rt)?.Available }"
            :disabled="!!removing || !!updating || installing"
            :title="
              updateFor(rt)?.Available
                ? `Update to ${updateFor(rt)?.Latest}`
                : 'Reinstall this runtime from the latest Temurin release'
            "
            @click="update(rt)"
          >
            <span v-if="updating === rt.ID" class="spinner" />
            <Icon v-else name="refresh" :size="11" />
            Update
          </button>
          <button
            class="btn xs danger"
            :disabled="!!removing || !!updating || installing"
            @click="remove(rt)"
          >
            <span v-if="removing === rt.ID" class="spinner" />
            <Icon v-else name="trash" :size="11" />
            Remove
          </button>
        </div>
      </div>
    </div>

    <div v-else class="empty-state">
      <Icon name="coffee" :size="22" />
      <strong>No Java runtimes installed</strong>
      <span>Install one above, or just create an instance: Anvil picks the right Java automatically.</span>
    </div>
  </div>
</template>

<style scoped>
.java {
  display: flex;
  flex-direction: column;
  gap: 0.9rem;
}
.intro {
  display: flex;
  flex-direction: column;
  gap: 0.7rem;
}
.intro-head {
  align-items: flex-start;
  gap: 0.7rem;
}
.intro-head h2 {
  font-size: 0.95rem;
  font-weight: 600;
  margin-bottom: 0.2rem;
}
.coffee {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 34px;
  height: 34px;
  border-radius: 8px;
  background: var(--panel-2);
  color: var(--primary);
  flex: 0 0 auto;
}
.install-row {
  display: flex;
  align-items: flex-end;
  gap: 0.6rem;
  flex-wrap: wrap;
}
.list-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
}
.list-head h2 {
  font-size: 0.95rem;
  font-weight: 600;
}
.runtime-list {
  display: flex;
  flex-direction: column;
  gap: 0.5rem;
}
.runtime {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.7rem;
  padding: 0.7rem 0.85rem;
}
.runtime-main {
  display: flex;
  align-items: center;
  gap: 0.7rem;
  min-width: 0;
}
.java-badge {
  padding: 0.25rem 0.55rem;
  border-radius: 7px;
  background: rgba(232, 163, 61, 0.12);
  border: 1px solid rgba(232, 163, 61, 0.3);
  color: var(--primary);
  font-size: 0.74rem;
  font-weight: 650;
  white-space: nowrap;
}
.runtime-info {
  display: flex;
  flex-direction: column;
  gap: 0.05rem;
  min-width: 0;
}
.runtime-info strong {
  font-size: 0.82rem;
  font-weight: 600;
}
.version-row {
  gap: 0.4rem;
}
.path {
  max-width: min(52vw, 560px);
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
