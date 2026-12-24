import { ui } from "@risinghq/ui/vite";
import { defineConfig } from "vite";
import solid from "vite-plugin-solid";

export default defineConfig({
  plugins: [solid(), ui({ theme: "console", context: "app", prefs: true })],
  build: {
    outDir: "../dist",
    emptyOutDir: true,
    // The first browsers with light-dark(). For older ones the build rewrites it
    // in a way that a later layer of the theme resets to light.
    target: ["chrome123", "firefox120", "safari17.5"],
  },
  // `bun run dev` shows the bot that listens at this address.
  server: { proxy: { "/site": "http://127.0.0.1:8080" } },
});
