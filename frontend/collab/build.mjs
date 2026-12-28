// Bundles the live editing service into one file, so that it runs in the
// frontend image without node_modules.
import { build } from "esbuild";

await build({
  entryPoints: ["collab/main.mjs"],
  outfile: "collab/dist/collab.mjs",
  bundle: true,
  platform: "node",
  target: "node22",
  format: "esm",
  legalComments: "none",
  // Some dependencies are CommonJS and ask for Node's own modules.
  banner: {
    js: 'import { createRequire } from "node:module"; const require = createRequire(import.meta.url);',
  },
});
