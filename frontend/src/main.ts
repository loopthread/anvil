import { createApp } from "vue";
import App from "./App.vue";
import LoginView from "./views/LoginView.vue";
import { checkSession, isWeb } from "./lib/web";
import { toast } from "./lib/toast";
import "./styles.css";

function mount(component: unknown) {
  const app = createApp(component as never);
  // A component error should not leave the window silently broken: surface it
  // as a toast and keep the rest of the app usable.
  app.config.errorHandler = (err, _instance, info) => {
    console.error(err, info);
    toast(err instanceof Error ? err.message : "Something went wrong in the interface.", "error");
  };
  app.mount("#app");
}

async function boot() {
  // The web UI asks for the token before the app makes any API calls.
  if (isWeb && !(await checkSession())) {
    mount(LoginView);
    return;
  }
  mount(App);
}

void boot();
