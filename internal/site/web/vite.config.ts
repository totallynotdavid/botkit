import { ui } from "@risinghq/ui/vite";
import { defineConfig } from "vite";
import solid from "vite-plugin-solid";

export default defineConfig({
  plugins: [solid(), ui({ theme: "console", context: "app", prefs: true })],
  build: {
    outDir: "../dist",
    emptyOutDir: true,
  },
  // `bun run dev` shows the bot that listens at this address.
  server: { proxy: { "/site": "http://127.0.0.1:8080" } },
});
