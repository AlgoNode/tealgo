import { expect, test } from "bun:test";
import { buildArguments, isBuild, isTealGo, newest, registries, templatesOf } from "../src/logic";

test("a directive makes a TealGo file", () => {
  expect(isTealGo("a/vault.go", "// Doc.\n//\n//tealgo:app global=2,1\npackage p\n")).toBe(true);
  expect(isTealGo("a/owner.go", "//tealgo:package\npackage p\n")).toBe(true);
  expect(isTealGo("a/sig.go", "//tealgo:lsig\r\npackage p\r\n")).toBe(true);
  expect(isTealGo("a/main.go", "package main\n")).toBe(false);
  expect(isTealGo("a/main.go", "// see //tealgo:app\npackage main\n")).toBe(false);
  expect(isTealGo("a/main.go", "//tealgo:application\npackage main\n")).toBe(false);
  expect(isTealGo("a/vault_test.go", "//tealgo:app\npackage p\n")).toBe(false);
  expect(isTealGo("a/readme.md", "//tealgo:app\n")).toBe(false);
});

test("the longest key gives the templates", () => {
  const all = { "tariff.go": { FEE: "5" }, "b/tariff.go": { FEE: "6" }, "riff.go": { FEE: "7" } };
  expect(templatesOf("/x/a/tariff.go", all)).toEqual({ FEE: "5" });
  expect(templatesOf("/x/b/tariff.go", all)).toEqual({ FEE: "6" });
  expect(templatesOf("C:\\x\\b\\tariff.go", all)).toEqual({ FEE: "6" });
  expect(templatesOf("/x/other.go", all)).toEqual({});
});

test("a build has its options before the source", () => {
  expect(buildArguments("/x/t.go", "/x/out/t", 13, { "t.go": { FEE: "5", TO: "a b" } })).toEqual([
    "build",
    "-o",
    "/x/out/t",
    "-debug",
    "-avm",
    "13",
    "-D",
    "FEE=5",
    "-D",
    "TO=a b",
    "/x/t.go",
  ]);
});

test("only a build is replaced", () => {
  expect(isBuild(["approval.bin", "approval.map.json", "manifest.json"])).toBe(true);
  expect(isBuild(["program.map.json", "manifest.json"])).toBe(true);
  expect(isBuild(["manifest.json"])).toBe(false);
  expect(isBuild(["vault.go"])).toBe(false);
  expect(isBuild([])).toBe(false);
});

test("the newest trace and its registry", () => {
  expect(newest([])).toBeUndefined();
  const list = [
    { file: "p-T.001", time: 5 },
    { file: "p-T.003", time: 7 },
    { file: "p-T.002", time: 7 },
  ];
  expect(newest(list)).toBe("p-T.003");
  expect(list[0]?.file).toBe("p-T.001");
  expect(registries("/w/debug_traces/p-T.003-refused.trace.avm.json")).toEqual([
    "/w/debug_traces/p-T.003-refused.sources.avm.json",
    "/w/.algokit/sources/sources.avm.json",
  ]);
});
