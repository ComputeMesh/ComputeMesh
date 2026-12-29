import { defineConfig } from "vitepress";

export default defineConfig({
  title: "ComputeMesh",
  description: "A marketplace where companies share idle computers and run work on each other's.",
  head: [['link', { rel: 'icon', type: 'image/svg+xml', href: '/logo.svg' }]],
  themeConfig: {
    logo: '/logo.svg',
    search: { provider: "local" },
    nav: [
      { text: "Get started", link: "/guide/getting-started" },
      { text: "Why ComputeMesh", link: "/guide/why" },
      { text: "How it works", link: "/guide/how-it-works" },
      { text: "Architecture", link: "/guide/architecture" },
      { text: "Security", link: "/guide/security" },
      { text: "Pricing", link: "/guide/pricing" },
      { text: "Status", link: "/guide/status" },
    ],
    sidebar: [
      { text: "Start here", items: [
        { text: "Get started", link: "/guide/getting-started" },
        { text: "Why ComputeMesh", link: "/guide/why" },
        { text: "How it works", link: "/guide/how-it-works" },
        { text: "Who it is for", link: "/guide/use-cases" },
        { text: "Architecture and networking", link: "/guide/architecture" },
      ] },
      { text: "For customers", items: [
        { text: "Run a job", link: "/guide/run-jobs" },
        { text: "AI workloads and agents", link: "/guide/ai" },
        { text: "Agent tasks", link: "/guide/agents" },
        { text: "Rent a Kubernetes cluster", link: "/guide/clusters" },
        { text: "CI/CD and AI assistants", link: "/guide/integrations" },
      ] },
      { text: "For providers", items: [
        { text: "Share your hardware", link: "/guide/providers" },
      ] },
      { text: "Trust and money", items: [
        { text: "Security", link: "/guide/security" },
        { text: "Pricing and billing", link: "/guide/pricing" },
        { text: "Roles and access", link: "/guide/roles" },
        { text: "Running ComputeMesh", link: "/guide/operations" },
        { text: "Product status", link: "/guide/status" },
      ] },
    ],
    socialLinks: [{ icon: "github", link: "https://github.com/ComputeMesh/ComputeMesh" }],
    outline: [2, 3],
  },
});
