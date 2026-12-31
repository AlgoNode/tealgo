// Runs inside VS Code. See run.ts.
import * as assert from "node:assert/strict";
import { existsSync, writeFileSync } from "node:fs";
import * as path from "node:path";
import * as vscode from "vscode";
import { debuggerId } from "../../src/logic";

const folder = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath ?? "";
const report: string[] = [];

async function until<T>(what: string, ask: () => T | undefined | false | Promise<T | undefined | false>): Promise<T> {
  for (let i = 0; i < 300; i++) {
    const answer = await ask();
    if (answer) return answer;
    await new Promise((done) => setTimeout(done, 200));
  }
  throw new Error(`waited too long for ${what}`);
}

const checks: Record<string, () => Promise<unknown>> = {
  async "a contract gets the language, an ordinary file and a test stay Go"() {
    for (const [name, language] of [
      ["testdata/oracle.go", "tealgo"],
      ["testdata/owner/owner.go", "tealgo"],
      ["contracts/oracle.go", "tealgo"],
      ["main.go", "go"],
      ["contracts/oracle_test.go", "go"],
    ] as const) {
      const file = path.join(folder, name);
      await vscode.window.showTextDocument(await vscode.workspace.openTextDocument(file), { preview: false });
      const find = () => vscode.workspace.textDocuments.find((d) => d.uri.fsPath === file)?.languageId;
      await until(`${name} as ${language}`, () => find() === language);
    }
  },

  async "the compiler reports an error and hover answers"() {
    const file = vscode.Uri.file(path.join(folder, "testdata/broken.go"));
    await vscode.window.showTextDocument(await vscode.workspace.openTextDocument(file));
    const found = await until("the error", () =>
      vscode.languages.getDiagnostics(file).find((d) => d.source === "tealgo"),
    );
    assert.equal(found.range.start.line, 8);
    assert.deepEqual(
      vscode.languages
        .getDiagnostics(file)
        .filter((d) => d.source !== "tealgo")
        .map((d) => d.message),
      [],
      "the Go tools report nothing in a contract",
    );
    const hovers = await vscode.commands.executeCommand<vscode.Hover[]>(
      "vscode.executeHoverProvider",
      vscode.Uri.file(path.join(folder, "testdata/oracle.go")),
      new vscode.Position(17, 25),
    );
    assert.ok(hovers.length > 0, "no hover");
  },

  async "gopls reports errors in an ordinary file and not in a contract"() {
    const main = vscode.Uri.file(path.join(folder, "main.go"));
    const own = await until("gopls", () => vscode.languages.getDiagnostics(main)[0]);
    assert.match(own.message, /undefined: missing/);
    await new Promise((done) => setTimeout(done, 8000)); // for the rest of the module
    const beside = vscode.languages.getDiagnostics(vscode.Uri.file(path.join(folder, "contracts/oracle.go")));
    report.push(`gopls outside of testdata: ${beside.length} errors, ${beside[0]?.message}`);
    const oracle = vscode.Uri.file(path.join(folder, "testdata/oracle.go"));
    assert.deepEqual(
      vscode.languages.getDiagnostics(oracle).map((d) => d.message),
      [],
    );
  },

  async "a build replaces only a build"() {
    const file = vscode.Uri.file(path.join(folder, "testdata/oracle.go"));
    const document = vscode.workspace.textDocuments.find((d) => d.uri.fsPath === file.fsPath);
    assert.ok(document);
    await vscode.window.showTextDocument(document);
    const dir = path.join(folder, "out/oracle");
    for (let i = 0; i < 2; i++) {
      assert.equal(await vscode.commands.executeCommand("tealgo.build"), dir);
      assert.ok(existsSync(path.join(dir, "sources.avm.json")));
    }
  },

  async "the last trace opens in the debugger, stops at a breakpoint and steps"() {
    assert.ok(vscode.extensions.getExtension(debuggerId), "the debugger is not installed");
    const source = vscode.Uri.file(process.env.TEALGO_SOURCE ?? "");
    await vscode.window.showTextDocument(await vscode.workspace.openTextDocument(source));
    vscode.debug.addBreakpoints([new vscode.SourceBreakpoint(new vscode.Location(source, new vscode.Position(17, 0)))]);
    const messages: { event?: string; body?: { reason?: string } }[] = [];
    vscode.debug.registerDebugAdapterTrackerFactory("avm", {
      createDebugAdapterTracker: () => ({ onDidSendMessage: (m) => messages.push(m) }),
    });
    const stops = () => messages.filter((m) => m.event === "stopped").map((m) => m.body?.reason);
    const frame = async () => {
      const session = vscode.debug.activeDebugSession;
      assert.ok(session);
      const { stackFrames } = await session.customRequest("stackTrace", { threadId: 1 });
      const top = stackFrames[0];
      return `${path.basename(top.source?.path ?? "")}:${top.line}`;
    };
    assert.equal(await vscode.commands.executeCommand("tealgo.debug"), true);
    await until("the entry", () => stops().length === 1);
    await vscode.commands.executeCommand("workbench.action.debug.continue");
    await until("the breakpoint", () => stops().length === 2);
    assert.deepEqual(stops(), ["entry", "breakpoint"]);
    assert.equal(await frame(), "oracle.go:18");
    await until("the editor at the line", () => {
      const editor = vscode.window.activeTextEditor;
      return editor?.document.uri.fsPath === source.fsPath && editor.selection.active.line === 17;
    });
    await vscode.commands.executeCommand("workbench.action.debug.stepOver");
    await until("the step", () => stops().length === 3);
    report.push(`after a step: ${stops().at(-1)} ${await frame()}`);
    await vscode.debug.stopDebugging();
  },
};

export async function run() {
  let failed = 0;
  for (const [name, check] of Object.entries(checks)) {
    try {
      await check();
      report.push(`ok ${name}`);
    } catch (error) {
      failed++;
      report.push(`FAIL ${name}: ${error instanceof Error ? error.message : error}`);
    }
  }
  writeFileSync(process.env.TEALGO_REPORT ?? "", `${report.join("\n")}\n`);
  if (failed) throw new Error(`${failed} checks failed`);
}
