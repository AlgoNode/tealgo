// The Go runtime stays in this worker so a compile never blocks typing.
self.ready = catalog => postMessage({ catalog: JSON.parse(catalog) });
self.onmessage = async ({ data }) => {
  try {
    if (data.wasm) {
      const gzip = Uint8Array.from(atob(data.wasm), c => c.charCodeAt(0));
      const stream = new Blob([gzip]).stream().pipeThrough(new DecompressionStream("gzip"));
      const go = new Go();
      const { instance } = await WebAssembly.instantiate(await new Response(stream).arrayBuffer(), go.importObject);
      await go.run(instance);
      throw new Error("Compiler stopped");
    }
    const result = JSON.parse(self.compileExample(data.id, data.source));
    postMessage({ serial: data.serial, result });
  } catch (error) {
    postMessage({ failure: String(error) });
  }
};
