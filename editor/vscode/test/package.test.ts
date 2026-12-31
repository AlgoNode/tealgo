import { expect, test } from "bun:test";
import { readdirSync, readFileSync } from "node:fs";
import { createRequire } from "node:module";
import oniguruma from "vscode-oniguruma";
import textmate from "vscode-textmate";

const root = `${import.meta.dir}/..`;
const repo = `${root}/../..`;
const read = (file: string) => readFileSync(file, "utf8");
const manifest = JSON.parse(read(`${root}/package.json`));

await oniguruma.loadWASM(readFileSync(createRequire(import.meta.url).resolve("vscode-oniguruma/release/onig.wasm")));
const files: Record<string, string> = {
  "source.tealgo": read(`${root}/syntaxes/tealgo.tmLanguage.json`),
  "tealgo.directives": read(`${root}/syntaxes/directives.tmLanguage.json`),
  // In the place of the Go grammar that comes with the editor.
  "source.go": JSON.stringify({
    scopeName: "source.go",
    patterns: [
      { name: "comment.line.double-slash.go", match: "//.*$" },
      { name: "comment.block.go", begin: "/\\*", end: "\\*/" },
      { name: "string.quoted.raw.go", begin: "`", end: "`" },
      { name: "keyword.go", match: "\\b(package|func)\\b" },
    ],
  }),
};
const registry = new textmate.Registry({
  onigLib: Promise.resolve({
    createOnigScanner: (patterns) => new oniguruma.OnigScanner(patterns),
    createOnigString: (text) => new oniguruma.OnigString(text),
  }),
  loadGrammar: async (scope) => (files[scope] ? textmate.parseRawGrammar(files[scope], `${scope}.json`) : null),
  getInjections: (scope) => (scope === "source.go" || scope === "source.tealgo" ? ["tealgo.directives"] : undefined),
});

async function scopes(language: string, text: string): Promise<string[]> {
  const grammar = await registry.loadGrammar(language);
  if (!grammar) throw new Error(language);
  let state = textmate.INITIAL;
  return text.split("\n").flatMap((line) => {
    const result = grammar.tokenizeLine(line, state);
    state = result.ruleStack;
    return result.tokens.map((t) => `${line.slice(t.startIndex, t.endIndex)}|${t.scopes.at(-1)}`);
  });
}

test("directives have colors in both languages", async () => {
  for (const language of ["source.go", "source.tealgo"]) {
    const got = await scopes(
      language,
      "//tealgo:method call NoOp,OptIn name=set_fee\npackage p // x\n//tealgo:methods",
    );
    expect(got).toContain("method|keyword.control.directive.tealgo");
    expect(got).toContain("NoOp|constant.language.tealgo");
    expect(got).toContain("OptIn|constant.language.tealgo");
    expect(got).toContain("name|variable.parameter.tealgo");
    expect(got).toContain("set_fee|string.unquoted.tealgo");
    expect(got).toContain("package|keyword.go");
    expect(got).toContain("// x|comment.line.double-slash.go");
    expect(got).toContain("//tealgo:methods|invalid.illegal.directive.tealgo");
  }
  const quoted = await scopes("source.tealgo", "`\n//tealgo:method\n`\n/*\n//tealgo:method\n*/");
  expect(quoted.filter((token) => token.includes("tealgo.tealgo") || token.includes("directive"))).toEqual([]);
});

test("the grammar knows every directive of our contracts", async () => {
  const seen = new Set<string>();
  for (const dir of ["m1/testdata", "docs/examples/testdata"]) {
    for (const file of readdirSync(`${repo}/${dir}`).filter((name) => name.endsWith(".go"))) {
      const lines = read(`${repo}/${dir}/${file}`)
        .split("\n")
        .filter((line) => line.startsWith("//tealgo:"));
      for (const line of lines) {
        const name = line.slice("//tealgo:".length).split(" ")[0];
        if (seen.has(line)) continue;
        seen.add(line);
        expect(await scopes("source.tealgo", line)).toContain(`${name}|keyword.control.directive.tealgo`);
      }
    }
  }
  expect(seen.size).toBeGreaterThan(20);
});

test("the manifest and the code name the same things", () => {
  const code = read(`${root}/src/extension.ts`);
  const commands = manifest.contributes.commands.map((c: { command: string }) => c.command);
  expect([...code.matchAll(/registerCommand\("([^"]+)"/g)].map((m) => m[1]).sort()).toEqual(commands.sort());
  const settings = Object.keys(manifest.contributes.configuration.properties).map((key) => key.replace("tealgo.", ""));
  expect([...code.matchAll(/all\.get<[^>]+>\("([^"]+)"/g)].map((m) => m[1] ?? "").sort()).toEqual(settings.sort());
  expect(manifest.extensionDependencies).toBeUndefined();
});
