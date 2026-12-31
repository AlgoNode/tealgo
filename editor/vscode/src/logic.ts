// What the extension decides without the editor.
import * as path from "node:path";

/** The extension that has the AVM debugger. It reads our maps and traces as they are. */
export const debuggerId = "algorandfoundation.algokit-avm-vscode-debugger";

export type Templates = Record<string, Record<string, string>>;

/**
 * Tells a TealGo file from an ordinary Go file by a directive in its first lines. The Go tools report its built-in
 * operations as undefined, so it gets a language of its own. Tests are always Go.
 */
export function isTealGo(file: string, head: string): boolean {
  return file.endsWith(".go") && !file.endsWith("_test.go") && /^\/\/tealgo:(app|lsig|package)\b/m.test(head);
}

/** The template values of a file. The longest key that is its name or the end of its path wins, as in the server. */
export function templatesOf(file: string, all: Templates): Record<string, string> {
  const name = `/${file.replaceAll("\\", "/")}`;
  const keys = Object.keys(all).filter((key) => name.endsWith(`/${key}`));
  keys.sort((a, b) => b.length - a.length);
  return all[keys[0] ?? ""] ?? {};
}

/** The arguments of a build. The directory comes first, then the options, then the source. */
export function buildArguments(file: string, dir: string, avm: number, templates: Templates): string[] {
  const values = Object.entries(templatesOf(file, templates)).flatMap(([name, value]) => ["-D", `${name}=${value}`]);
  return ["build", "-o", dir, "-debug", "-avm", String(avm), ...values, file];
}

/** Whether a directory is a build, which the next one may replace. Anything else stays. */
export function isBuild(files: string[]): boolean {
  return files.includes("manifest.json") && (files.includes("approval.map.json") || files.includes("program.map.json"));
}

export interface Trace {
  file: string;
  time: number;
}

/** The newest trace. Tests number theirs, which decides between two of one moment. */
export function newest(traces: Trace[]): string | undefined {
  return traces.toSorted((a, b) => b.time - a.time || (a.file < b.file ? 1 : -1))[0]?.file;
}

/** The registries that can belong to a trace, the best one first. See tealtest/trace.go. */
export function registries(trace: string): string[] {
  const folder = path.dirname(path.dirname(trace));
  return [
    trace.replace(/\.trace\.avm\.json$/, ".sources.avm.json"),
    path.join(folder, ".algokit", "sources", "sources.avm.json"),
  ];
}
