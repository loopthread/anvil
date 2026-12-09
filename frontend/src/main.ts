import { createApp } from "vue";
import App from "./App.vue";
import { toast } from "./lib/toast";
import "./styles.css";

const app = createApp(App);

// A component error should not leave the window silently broken: surface it
// as a toast and keep the rest of the app usable.
app.config.errorHandler = (err, _instance, info) => {
  console.error(err, info);
  toast(err instanceof Error ? err.message : "Something went wrong in the interface.", "error");
};

app.mount("#app");
