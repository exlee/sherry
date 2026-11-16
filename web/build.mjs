// Bundles the editor into internal/server/dist, which the Go binary embeds.
import { build } from "esbuild";
import { copyFile, mkdir } from "node:fs/promises";

const out = new URL("../internal/server/dist/", import.meta.url);
await mkdir(out, { recursive: true });

await build({
  entryPoints: ["src/main.ts"],
  bundle: true,
  minify: true,
  format: "iife",
  target: "es2022",
  outfile: new URL("app.js", out).pathname,
  legalComments: "eof",
  logLevel: "info",
});

await copyFile("index.html", new URL("index.html", out));
