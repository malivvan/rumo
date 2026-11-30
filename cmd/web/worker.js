// SharedWorker bootstrap. Loads the Go WASM runtime once and serves every
// page tab that connects through the standard SharedWorker MessagePort
// protocol. The runtime itself (in main_js.go) installs the global `rumo`
// API and registers an `onconnect` handler that the Go side controls.

const assetQuery = self.location.search;
importScripts("./exec.js" + assetQuery);

const go = new Go();
async function instantiateWasm() {
    const response = await fetch("./rumo.wasm" + assetQuery);
    if (!response.ok) throw new Error(`fetching rumo.wasm: HTTP ${response.status}`);
    if (WebAssembly.instantiateStreaming &&
        response.headers.get("content-type")?.split(";")[0].trim() === "application/wasm") {
        return WebAssembly.instantiateStreaming(response, go.importObject);
    }
    return WebAssembly.instantiate(await response.arrayBuffer(), go.importObject);
}

const pending = [];
let startupError = null;
function failStartup(err) {
    startupError = "rumo: failed to start wasm: " + (err.message || String(err));
    console.error(startupError);
    for (const e of pending.splice(0)) {
        e.ports[0].postMessage({ type: "startup-error", error: startupError });
    }
}

const queueConnection = (e) => {
    if (startupError) {
        e.ports[0].postMessage({ type: "startup-error", error: startupError });
    } else {
        pending.push(e);
    }
};
self.onconnect = queueConnection;

instantiateWasm()
    .then((res) => {
        const running = go.run(res.instance);
        if (self.onconnect === queueConnection) {
            throw new Error("wasm did not install the SharedWorker connection handler");
        }
        running.then(() => failStartup(new Error("wasm runtime exited")), failStartup);
        for (const e of pending.splice(0)) {
            self.onconnect(e);
        }
    })
    .catch(failStartup);
