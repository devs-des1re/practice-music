import { defineConfig } from "@krate/core";

export default defineConfig({
  entry: "src/pages/index.tsx",
  pagesDir: "src/pages",
  outDir: "dist",
  site: { icon: "/logo.svg" },
  devServer: { overlay: false },
  native: {
    appId: "com.devs-des1re.practice-music",
    productName: "PracticeMusic",
    version: "0.1.0-alpha.4",
    icons: "assets/icon.png",
    window: {
      width: 1280,
      height: 800,
      titleBar: "none",
    },
    permissions: ["dialog", "app", "window"],
    media: {
      usage: { microphone: "PracticeMusic reads your instrument or line input so you can hear it in the mix." },
    },
    lean: { ignore: ["KR7272"] },
    viewTransitions: "auto",
  },
});
