import { defaultClientConditions, defineConfig, type Plugin } from "vite";

// The development-only test palette (#1950): under the dev server (npm run dev), ?palette=debug loads
// dev/tokens.debug.css, which gives every colour token a loud value so a colour that is not a token stands out.
// apply: "serve" keeps it out of every build, so it never reaches internal/webui/dist.
function debugPalette(): Plugin {
  return {
    name: "kukeon-debug-palette",
    apply: "serve",
    transformIndexHtml: () => [{
      tag: "script",
      injectTo: "head",
      children: 'if (new URLSearchParams(location.search).get("palette") === "debug") { const link = document.createElement("link"); link.rel = "stylesheet"; link.href = "/dev/tokens.debug.css"; document.head.append(link); }',
    }],
  };
}

// The console kuke serve embeds: built from the workspace packages' sources (the @kukeon/source export
// condition), not their published dist/, into internal/webui/dist, which internal/webui embeds.
export default defineConfig({
  plugins: [debugPalette()],
  resolve: { conditions: ["@kukeon/source", ...defaultClientConditions] },
  build: {
    outDir: "../../../internal/webui/dist",
    emptyOutDir: true,
  },
});
