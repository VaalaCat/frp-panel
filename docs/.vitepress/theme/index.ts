import "@fontsource/ibm-plex-sans/400.css"
import "@fontsource/ibm-plex-sans/500.css"
import "@fontsource/ibm-plex-sans/600.css"
import "@fontsource-variable/noto-serif"
import "@fontsource-variable/jetbrains-mono"
import type { Theme } from "vitepress"
import Layout from "./Layout.vue"
import Scene from "./scenes/Scene.vue"
import SQLiteMigration from "../components/SQLiteMigration.vue"
import "./styles/base.css"
import "./styles/prose.css"
import "./styles/scenes.css"

export default {
  Layout,
  enhanceApp({ app }) {
    app.component("Scene", Scene)
    app.component("SQLiteMigration", SQLiteMigration)
  },
} satisfies Theme
