<script setup lang="ts">
import { ref } from "vue";
import BrandMark from "../components/BrandMark.vue";
import { login } from "../lib/web";

const token = ref("");
const busy = ref(false);
const error = ref("");

async function submit() {
  const value = token.value.trim();
  if (!value || busy.value) return;
  busy.value = true;
  error.value = "";
  try {
    await login(value);
    // Boot the app again now that the session cookie is set.
    window.location.reload();
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e);
    busy.value = false;
  }
}
</script>

<template>
  <div class="login-page">
    <form class="login-card" @submit.prevent="submit">
      <div class="brand">
        <BrandMark :size="44" />
        <div>
          <h1>Anvil</h1>
          <p>Minecraft server manager</p>
        </div>
      </div>
      <p class="hint">
        Enter the web token printed by the server (or set with
        <code>--token</code> / <code>ANVIL_WEB_TOKEN</code>).
      </p>
      <label class="field">
        <span>Web token</span>
        <input
          v-model="token"
          type="password"
          autocomplete="current-password"
          autofocus
          spellcheck="false"
          placeholder="Paste the token"
          @keydown.enter.prevent="submit"
        />
      </label>
      <button class="submit" type="submit" :disabled="busy || !token.trim()">
        {{ busy ? "Signing in…" : "Sign in" }}
      </button>
      <p v-if="error" class="error">{{ error }}</p>
    </form>
  </div>
</template>

<style scoped>
.login-page {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 24px;
  background:
    radial-gradient(900px 500px at 20% -10%, rgba(232, 163, 61, 0.12), transparent 60%),
    var(--bg);
}
.login-card {
  width: min(380px, 100%);
  display: flex;
  flex-direction: column;
  gap: 16px;
  padding: 28px;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  box-shadow: 0 20px 60px rgba(0, 0, 0, 0.35);
}
.brand {
  display: flex;
  align-items: center;
  gap: 12px;
}
.brand h1 {
  font-size: 20px;
  letter-spacing: -0.01em;
}
.brand p {
  color: var(--muted);
  font-size: 12px;
}
.hint {
  color: var(--text-dim);
  font-size: 13px;
}
.hint code {
  font-family: var(--mono);
  font-size: 12px;
  color: var(--text);
  background: var(--panel-2);
  padding: 1px 5px;
  border-radius: 5px;
}
.field {
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
  color: var(--muted);
}
.field input {
  padding: 10px 12px;
  background: var(--bg-soft);
  border: 1px solid var(--border-strong);
  border-radius: var(--radius);
  color: var(--text);
  font-family: var(--mono);
  user-select: text;
}
.field input:focus {
  border-color: var(--primary);
  box-shadow: var(--focus-ring);
  outline: none;
}
.submit {
  padding: 10px 14px;
  border: none;
  border-radius: var(--radius);
  background: var(--primary);
  color: var(--primary-ink);
  font-weight: 600;
}
.submit:hover:not(:disabled) {
  background: var(--primary-strong);
}
.submit:disabled {
  opacity: 0.55;
}
.error {
  color: var(--danger);
  font-size: 13px;
}
</style>
