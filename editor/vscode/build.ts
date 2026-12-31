// Bundles the extension and collects the licenses of what is inside.
import { existsSync, readdirSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { build } from "esbuild";

rmSync("dist", { recursive: true, force: true });
const result = await build({
  entryPoints: ["src/extension.ts"],
  outfile: "dist/extension.js",
  bundle: true,
  minify: true,
  platform: "node",
  format: "cjs",
  target: "node20",
  external: ["vscode"],
  metafile: true,
});

const packages = new Set<string>();
for (const file of Object.keys(result.metafile.inputs)) {
  const found = file.match(/^(.*node_modules\/(?:@[^/]+\/)?[^/]+)\//)?.[1];
  if (found) packages.add(found);
}
let notices = "This extension contains the following packages.\n";
for (const dir of [...packages].sort()) {
  const about = JSON.parse(readFileSync(`${dir}/package.json`, "utf8"));
  const license = readdirSync(dir).find((name) => /^licen[cs]e/i.test(name));
  if (!license || !existsSync(`${dir}/${license}`)) throw new Error(`${dir} has no license file`);
  notices += `\n${about.name} ${about.version}, ${about.license}\n\n${readFileSync(`${dir}/${license}`, "utf8").trim()}\n`;
}
writeFileSync("dist/NOTICES.txt", notices);
