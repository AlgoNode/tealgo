import { execFile } from "node:child_process";
import { existsSync } from "node:fs";
import { mkdir, readdir, rename, rm } from "node:fs/promises";
import * as path from "node:path";
import { promisify } from "node:util";
import * as vscode from "vscode";
import { LanguageClient } from "vscode-languageclient/node";
import { buildArguments, debuggerId, isBuild, isTealGo, newest, registries, type Templates } from "./logic";

const help = "https://github.com/AlgoNode/tealgo/blob/main/docs/EDITOR.md#vs-code";

let client: LanguageClient | undefined;
let wanted = false;
let output: vscode.LogOutputChannel;
let starting: Promise<void> = Promise.resolve();

function settings() {
  const all = vscode.workspace.getConfiguration("tealgo");
  return {
    compiler: all.get<string>("path", "tealgo"),
    server: all.get<string>("server.path", "tealgo-lsp"),
    avm: all.get<number>("avm", 14),
    templates: all.get<Templates>("templates", {}),
    output: all.get<string>("output", "out"),
  };
}

/** Takes a TealGo file away from the Go tools and starts the server for the first one. */
async function open(document: vscode.TextDocument) {
  if (document.uri.scheme !== "file") return;
  const end = document.lineAt(Math.min(document.lineCount, 50) - 1).range.end;
  if (
    document.languageId === "go" &&
    isTealGo(document.uri.path, document.getText(new vscode.Range(0, 0, end.line, end.character)))
  ) {
    // This closes the document and opens it again with the other language.
    await vscode.languages.setTextDocumentLanguage(document, "tealgo");
  } else if (document.languageId === "tealgo" && !wanted) {
    wanted = true;
    await start();
  }
}

/** Starts and stops happen one after the other. */
function start(): Promise<void> {
  starting = starting.then(async () => {
    const { server, avm, templates } = settings();
    const old = client;
    client = new LanguageClient(
      "tealgo",
      "TealGo",
      { command: server },
      {
        documentSelector: [{ scheme: "file", language: "tealgo" }],
        initializationOptions: { avm, templates },
        outputChannel: output,
      },
    );
    try {
      if (old?.isRunning()) await old.stop();
      await client.start();
    } catch (error) {
      output.appendLine(String(error));
      await missing(`The language server ${server} does not start.`);
    }
  });
  return starting;
}

async function missing(what: string) {
  if ((await vscode.window.showErrorMessage(what, "How to Install")) === "How to Install") {
    await vscode.env.openExternal(vscode.Uri.parse(help));
  }
}

/** Builds the open contract. The last good build stays until the new one is complete. */
async function build(): Promise<string | undefined> {
  const document = vscode.window.activeTextEditor?.document;
  const folder = document && vscode.workspace.getWorkspaceFolder(document.uri);
  if (document?.languageId !== "tealgo" || !folder) {
    vscode.window.showErrorMessage("Open a TealGo contract in a folder first.");
    return;
  }
  await document.save();
  const { compiler, avm, templates, output: below } = settings();
  const file = document.uri.fsPath;
  const root = path.resolve(folder.uri.fsPath, below);
  const target = path.join(root, path.basename(file, ".go"));
  const next = path.join(root, `.${path.basename(target)}.next`);
  try {
    if (existsSync(target) && !isBuild(await readdir(target))) {
      throw new Error(`${target} is not a build and stays as it is. Set tealgo.output to another directory.`);
    }
    await mkdir(root, { recursive: true });
    await rm(next, { recursive: true, force: true });
    const { stderr } = await promisify(execFile)(compiler, buildArguments(file, next, avm, templates), {
      cwd: folder.uri.fsPath,
    });
    await rm(target, { recursive: true, force: true });
    await rename(next, target);
    output.appendLine(`${file}: built for AVM ${avm} in ${target}\n${stderr}`);
    vscode.window.setStatusBarMessage(`TealGo: ${path.relative(folder.uri.fsPath, target)}`, 5000);
    return target;
  } catch (error) {
    const failed = error as { code?: string; stderr?: string; message: string };
    if (failed.code === "ENOENT") {
      await missing(`The compiler ${compiler} is not installed.`);
      return;
    }
    output.appendLine(failed.stderr || failed.message);
    output.show(true);
    vscode.window.showErrorMessage((failed.stderr || failed.message).split("\n")[0] ?? "");
  }
}

/** Opens the trace of the last call that a test has made in the AVM debugger. */
async function debug(): Promise<boolean> {
  const files = await vscode.workspace.findFiles("**/debug_traces/*.trace.avm.json", "**/node_modules/**");
  const traces = await Promise.all(
    files.map(async (uri) => ({ file: uri.fsPath, time: (await vscode.workspace.fs.stat(uri)).mtime })),
  );
  const trace = newest(traces);
  const folder = trace && vscode.workspace.getWorkspaceFolder(vscode.Uri.file(trace));
  if (!trace || !folder) {
    const command = `TEALGO_TRACE="${vscode.workspace.workspaceFolders?.[0]?.uri.fsPath ?? "$PWD"}" go test ./...`;
    const copy = "Copy Command";
    if ((await vscode.window.showInformationMessage("No trace yet. Run the tests with TEALGO_TRACE.", copy)) === copy) {
      await vscode.env.clipboard.writeText(command);
    }
    return false;
  }
  if (!vscode.extensions.getExtension(debuggerId)) {
    const install = "Install";
    if ((await vscode.window.showErrorMessage("This needs the AlgoKit AVM Debugger.", install)) === install) {
      await vscode.commands.executeCommand("workbench.extensions.installExtension", debuggerId);
    }
    return false;
  }
  return vscode.debug.startDebugging(folder, {
    type: "avm",
    request: "launch",
    name: path.basename(trace, ".trace.avm.json"),
    simulateTraceFile: trace,
    programSourcesDescriptionFile: registries(trace).find((file) => existsSync(file)),
    stopOnEntry: true,
  });
}

export async function activate(context: vscode.ExtensionContext) {
  output = vscode.window.createOutputChannel("TealGo", { log: true });
  context.subscriptions.push(
    output,
    vscode.workspace.onDidOpenTextDocument(open),
    vscode.workspace.onDidSaveTextDocument(open), // a directive can come later
    vscode.workspace.onDidChangeConfiguration(async (change) => {
      if (wanted && ["server.path", "avm", "templates"].some((key) => change.affectsConfiguration(`tealgo.${key}`))) {
        await start();
      }
    }),
    vscode.commands.registerCommand("tealgo.build", build),
    vscode.commands.registerCommand("tealgo.debug", debug),
  );
  await Promise.all(vscode.workspace.textDocuments.map(open));
}

export async function deactivate() {
  await starting;
  if (client?.isRunning()) await client.stop();
}
