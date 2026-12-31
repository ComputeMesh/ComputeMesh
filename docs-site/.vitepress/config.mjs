import { copyFileSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { defineConfig } from "vitepress";

// The pages as plain text for AI assistants: llms.txt lists them, llms-full.txt
// holds them all, and each is also there as Markdown.
function plainText({ srcDir, outDir, site }) {
  const address = "https://docs.computemesh.io";
  let list = `# ${site.title}\n\n> ${site.description}\n`, all = list;
  for (const group of site.themeConfig.sidebar) {
    list += `\n## ${group.text}\n\n`;
    for (const { text, link } of group.items) {
      const page = readFileSync(join(srcDir, link + ".md"), "utf8").replace(/^---\n[\s\S]*?\n---\n/, "").trim();
      copyFileSync(join(srcDir, link + ".md"), join(outDir, link + ".md"));
      list += `- [${text}](${address}${link}.md)\n`;
      all += `\n---\n\nSource: ${address}${link}.html\n\n${page}\n`;
    }
  }
  writeFileSync(join(outDir, "llms.txt"), `${list}\n## Everything in one file\n\n- [All pages](${address}/llms-full.txt)\n`);
  writeFileSync(join(outDir, "llms-full.txt"), all);
}

export default defineConfig({
  buildEnd: plainText,
  title: "ComputeMesh",
  description: "The open-source marketplace for computing power between companies.",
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
        { text: "Provider, consumer and operator", link: "/guide/participants" },
        { text: "How it works", link: "/guide/how-it-works" },
        { text: "Why ComputeMesh", link: "/guide/why" },
        { text: "Use cases", link: "/guide/use-cases" },
        { text: "Feature availability", link: "/guide/availability" },
        { text: "Try it on your computer", link: "/guide/try-it" },
      ] },
      { text: "Guides", items: [
        { text: "Job, pod or booking", link: "/guide/compare" },
        { text: "Text from a PDF", link: "/guide/example" },
        { text: "Speech to text on a GPU", link: "/guide/guide-speech" },
        { text: "Run Qwen, an open model", link: "/guide/guide-qwen" },
        { text: "Documents for Haystack", link: "/guide/guide-haystack" },
        { text: "Your Python script", link: "/guide/guide-script" },
        { text: "Long work that survives a stop", link: "/guide/guide-resume" },
      ] },
      { text: "For consumers", items: [
        { text: "Run a job", link: "/guide/run-jobs" },
        { text: "Book a machine", link: "/guide/bookings" },
        { text: "One job on several machines", link: "/guide/teams" },
        { text: "Storage and data", link: "/guide/storage" },
        { text: "Data platforms and SQL", link: "/guide/data-tools" },
        { text: "Location, latency and energy", link: "/guide/placement" },
        { text: "Pods with SSH", link: "/guide/pods" },
        { text: "Web apps", link: "/guide/web-apps" },
        { text: "AI workloads", link: "/guide/ai" },
        { text: "AI agents", link: "/guide/agents" },
        { text: "Notebooks and endpoints", link: "/guide/notebooks" },
        { text: "Kubernetes clusters", link: "/guide/clusters" },
        { text: "CI/CD and AI assistants", link: "/guide/integrations" },
      ] },
      { text: "For providers", items: [
        { text: "Share your hardware", link: "/guide/providers" },
        { text: "Your offer and partners", link: "/guide/provider-offer" },
        { text: "Manage your machines", link: "/guide/provider-machines" },
        { text: "Supported platforms", link: "/guide/platforms" },
      ] },
      { text: "For operators", items: [
        { text: "Host your own server", link: "/guide/hosting" },
        { text: "Use it inside your company", link: "/guide/internal-use" },
        { text: "Operate the platform", link: "/guide/operations" },
        { text: "Server settings", link: "/guide/configuration" },
      ] },
      { text: "Security and governance", items: [
        { text: "Security", link: "/guide/security" },
        { text: "Security questions", link: "/guide/security-questions" },
        { text: "Data protection", link: "/guide/data-protection" },
        { text: "Shared responsibility", link: "/guide/responsibilities" },
        { text: "Roles and access", link: "/guide/roles" },
        { text: "Confidential jobs", link: "/guide/confidential" },
        { text: "Pricing and billing", link: "/guide/pricing" },
      ] },
      { text: "Reference", items: [
        { text: "Architecture and networking", link: "/guide/architecture" },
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
