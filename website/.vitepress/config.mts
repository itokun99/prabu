import { defineConfig } from "vitepress";

// Vercel serves the project from the domain root, so the default base is '/'.
// Set VITEPRESS_BASE when hosting the site under a sub-path.
const base = process.env.VITEPRESS_BASE ?? "/";

export default defineConfig({
  title: "Prabu",
  description: "Personal Assistant / AI setup for your homelab",
  base,
  cleanUrls: true,
  lang: "en-US",
  head: [["meta", { name: "theme-color", content: "#1f6feb" }]],

  themeConfig: {
    nav: [
      { text: "Guide", link: "/guide/getting-started", activeMatch: "/guide/" },
      { text: "Reference", link: "/reference/cli", activeMatch: "/reference/" },
      { text: "Security", link: "/guide/security-model" },
    ],

    sidebar: {
      "/guide/": [
        {
          text: "Guide",
          items: [
            { text: "Getting started", link: "/guide/getting-started" },
            { text: "Setup flow", link: "/guide/setup-flow" },
            { text: "Telegram usage", link: "/guide/telegram" },
            { text: "Security model", link: "/guide/security-model" },
            { text: "Lifecycle commands", link: "/guide/lifecycle" },
            { text: "Development", link: "/guide/development" },
          ],
        },
        {
          text: "Reference",
          items: [
            { text: "CLI commands", link: "/reference/cli" },
            { text: "Bridge tools", link: "/reference/bridge-tools" },
            { text: "Multi-agent (exploration)", link: "/reference/multi-agent" },
            { text: "Repository structure", link: "/reference/repository" },
          ],
        },
      ],
      "/reference/": [
        {
          text: "Reference",
          items: [
            { text: "CLI commands", link: "/reference/cli" },
            { text: "Bridge tools", link: "/reference/bridge-tools" },
            { text: "Multi-agent (exploration)", link: "/reference/multi-agent" },
            { text: "Repository structure", link: "/reference/repository" },
          ],
        },
        {
          text: "Guide",
          items: [
            { text: "Getting started", link: "/guide/getting-started" },
            { text: "Setup flow", link: "/guide/setup-flow" },
            { text: "Telegram usage", link: "/guide/telegram" },
            { text: "Security model", link: "/guide/security-model" },
            { text: "Lifecycle commands", link: "/guide/lifecycle" },
            { text: "Development", link: "/guide/development" },
          ],
        },
      ],
    },

    socialLinks: [
      { icon: "github", link: "https://github.com/itokun99/prabu" },
    ],

    search: { provider: "local" },

    editLink: {
      pattern: "https://github.com/itokun99/prabu/edit/main/website/:path",
      text: "Edit this page on GitHub",
    },

    outline: { level: [2, 3] },

    footer: {
      message: "Released under CC BY-NC 4.0.",
      copyright: "Prabu — Personal Assistant / AI setup for your homelab",
    },

    docFooter: { prev: "Previous page", next: "Next page" },
  },
});
