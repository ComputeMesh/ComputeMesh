import { defineConfig } from "vitepress";

export default defineConfig({
  title: "ComputeMesh",
  description: "A marketplace where companies share GPUs and other computing power with partners they trust.",
  head: [['link', { rel: 'icon', type: 'image/svg+xml', href: '/logo.svg' }]],
  themeConfig: {
    logo: '/logo.svg',
    search: { provider: "local" },
    nav: [
      { text: "Get started", link: "/guide/getting-started" },
      { text: "Architecture", link: "/guide/architecture" },
      { text: "Security", link: "/guide/security" },
      { text: "Pricing", link: "/guide/pricing" },
      { text: "API", link: "/guide/api" },
      { text: "Open the app", link: "https://computemesh.io" },
    ],
    sidebar: [
      { text: "Start here", items: [
        { text: "Get started", link: "/guide/getting-started" },
        { text: "Why ComputeMesh", link: "/guide/why" },
        { text: "How it works", link: "/guide/how-it-works" },
        { text: "Use cases", link: "/guide/use-cases" },
        { text: "Feature availability", link: "/guide/availability" },
        { text: "Try it on your computer", link: "/guide/try-it" },
      ] },
      { text: "Run work", items: [
        { text: "Run a job", link: "/guide/run-jobs" },
        { text: "Storage and data", link: "/guide/storage" },
        { text: "Location, latency and energy", link: "/guide/placement" },
        { text: "Pods with SSH", link: "/guide/pods" },
        { text: "Web apps", link: "/guide/web-apps" },
        { text: "AI workloads", link: "/guide/ai" },
        { text: "AI agents", link: "/guide/agents" },
        { text: "Notebooks and endpoints", link: "/guide/notebooks" },
        { text: "Kubernetes clusters", link: "/guide/clusters" },
        { text: "CI/CD and AI assistants", link: "/guide/integrations" },
      ] },
      { text: "Provide hardware", items: [
        { text: "Share your hardware", link: "/guide/providers" },
        { text: "Supported platforms", link: "/guide/platforms" },
      ] },
      { text: "Security and governance", items: [
        { text: "Security", link: "/guide/security" },
        { text: "Confidential jobs", link: "/guide/confidential" },
        { text: "Data protection", link: "/guide/data-protection" },
        { text: "Shared responsibility", link: "/guide/responsibilities" },
        { text: "Roles and access", link: "/guide/roles" },
        { text: "Pricing and billing", link: "/guide/pricing" },
      ] },
      { text: "Operate", items: [
        { text: "Architecture and networking", link: "/guide/architecture" },
        { text: "Host your own server", link: "/guide/hosting" },
        { text: "Operate the platform", link: "/guide/operations" },
        { text: "Server settings", link: "/guide/configuration" },
      ] },
      { text: "Reference", items: [
        { text: "API", link: "/guide/api" },
        { text: "Troubleshooting", link: "/guide/troubleshooting" },
        { text: "Glossary", link: "/guide/glossary" },
        { text: "Product status", link: "/guide/status" },
        { text: "Release notes", link: "/guide/releases" },
      ] },
    ],
    socialLinks: [{ icon: "github", link: "https://github.com/ComputeMesh/ComputeMesh" }],
    outline: [2, 3],
  },
});
