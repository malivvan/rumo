// SharedWorker bootstrap. Loads the Go WASM runtime once and serves every
// page tab that connects through the standard SharedWorker MessagePort
// protocol. The runtime itself (in main_js.go) installs the global `rumo`
// API and registers an `onconnect` handler that the Go side controls.

importScripts("./wasm_exec.js");

const go = new Go();
function instantiateWasm() {
    if (WebAssembly.instantiateStreaming) {
        return WebAssembly.instantiateStreaming(fetch("./rumo.wasm"), go.importObject)
            .catch(() => fetch("./rumo.wasm")
                .then((r) => r.arrayBuffer())
                .then((buf) => WebAssembly.instantiate(buf, go.importObject)));
    }
    return fetch("./rumo.wasm")
        .then((r) => r.arrayBuffer())
        .then((buf) => WebAssembly.instantiate(buf, go.importObject));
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

self.onconnect = (e) => {
    if (startupError) {
        e.ports[0].postMessage({ type: "startup-error", error: startupError });
    } else {
        pending.push(e);
    }
};

instantiateWasm()
    .then((res) => {
        // go.run never resolves under normal use - main() calls select{}.
        // We deliberately don't await it; the Go side will wire onconnect
        // synchronously during startup.
        go.run(res.instance).catch(failStartup);
        for (const e of pending.splice(0)) {
            self.onconnect(e);
        }
    })
    .catch(failStartup);
