// Tries the extension in VS Code with a profile of its own. Not part of bun test, because it needs a display and
// extensions of others:
//
//   xvfb-run -a bun test/editor/run.ts WORK EXTENSIONS FOLDER SOURCE
//
// WORK is a new directory for the profile. EXTENSIONS has the Go extension and the AVM debugger. FOLDER is one that
// tealtest wrote with TEALGO_TRACE_ALL. It becomes the workspace and gets more files. SOURCE is the contract of its
// last trace, docs/examples/testdata/oracle.go, in a call of publish by the admin. Two variables: CODE names the
// program of VS Code itself, not its launcher, and FILTER a directory that gopls leaves out.
import { cpSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import * as path from "node:path";
import { build } from "esbuild";

const [work = "", extensions = "", folder = "", source = ""] = process.argv.slice(2).map((name) => path.resolve(name));
const root = path.resolve(import.meta.dir, "../..");
mkdirSync(`${work}/profile/User`, { recursive: true });
cpSync(source, `${folder}/testdata/oracle.go`);
cpSync(source, `${folder}/contracts/oracle.go`);
writeFileSync(`${folder}/contracts/oracle_test.go`, "package oracle_test\n");
cpSync(`${root}/../../m1/testdata/shared/owner`, `${folder}/testdata/owner`, { recursive: true });
writeFileSync(`${folder}/go.mod`, "module example.com/try\n\ngo 1.25\n");
writeFileSync(`${folder}/main.go`, "package main\n\nfunc main() { missing() }\n");
writeFileSync(
  `${folder}/testdata/broken.go`,
  "//tealgo:app\npackage broken\n\n//tealgo:bare create NoOp\nfunc Create() {}\n\n//tealgo:method\nfunc Add(a uint64) uint64 {\n\treturn a + nothing\n}\n\n//tealgo:clear\nfunc Clear() bool { return true }\n",
);
writeFileSync(
  `${work}/profile/User/settings.json`,
  JSON.stringify({
    "security.workspace.trust.enabled": false,
    "telemetry.telemetryLevel": "off",
    "update.mode": "none",
    "extensions.autoCheckUpdates": false,
    "go.toolsManagement.checkForUpdates": "off",
    "go.toolsManagement.autoUpdate": false,
    gopls: process.env.FILTER ? { "build.directoryFilters": [process.env.FILTER] } : {},
  }),
);
await build({
  entryPoints: [`${root}/test/editor/suite.ts`],
  outfile: `${work}/suite.js`,
  bundle: true,
  platform: "node",
  format: "cjs",
  external: ["vscode"],
});
const code = Bun.spawnSync(
  [
    process.env.CODE ?? "code",
    `--extensionDevelopmentPath=${root}`,
    `--extensionTestsPath=${work}/suite.js`,
    `--user-data-dir=${work}/profile`,
    `--extensions-dir=${extensions}`,
    "--disable-gpu",
    "--skip-welcome",
    "--skip-release-notes",
    folder,
  ],
  {
    env: { ...process.env, TEALGO_REPORT: `${work}/report.txt`, TEALGO_SOURCE: source },
    stdout: "ignore",
    stderr: "ignore",
  },
);
console.log(readFileSync(`${work}/report.txt`, "utf8"));
process.exit(code.exitCode ?? 1);
