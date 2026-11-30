const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const read = (name) => fs.readFileSync(path.join(__dirname, name), "utf8");

async function testCoordinatorIdentity() {
    const workers = [];
    class SharedWorker {
        constructor(url, name) {
            workers.push({ url, name });
            this.port = {
                start() { queueMicrotask(() => this.onmessage({ data: { type: "ready" } })); },
                close() {},
            };
        }
        addEventListener() {}
    }
    const window = { location: { href: "https://example.test/rumo/" } };
    vm.runInNewContext(read("rumo.js"), { window, SharedWorker, URL, queueMicrotask, setTimeout, clearTimeout });
    await window.Rumo.connect("worker.js?build=one");
    await window.Rumo.connect("worker.js?build=one");
    await window.Rumo.connect("worker.js?build=two");
    await window.Rumo.connect("worker.js");
    assert.equal(workers[0].name, workers[1].name);
    assert.notEqual(workers[0].name, workers[2].name);
    assert.equal(workers[3].name, "rumo-coordinator");
}

async function testWorkerAssetURLs() {
    let imported;
    let fetched;
    const self = { location: { search: "?build=one" } };
    class Go {
        constructor() { this.importObject = {}; }
        run() {
            self.onconnect = () => {};
            return new Promise(() => {});
        }
    }
    const context = {
        self, Go, console,
        importScripts: (url) => { imported = url; },
        fetch: async (url) => {
            fetched = url;
            return { ok: true, headers: { get: () => "application/wasm" } };
        },
        WebAssembly: { instantiateStreaming: async () => ({ instance: {} }) },
    };
    vm.runInNewContext(read("worker.js"), context);
    await new Promise((resolve) => setTimeout(resolve, 0));
    assert.equal(imported, "./exec.js?build=one");
    assert.equal(fetched, "./rumo.wasm?build=one");
}

async function testNavigationRevalidation() {
    const listeners = {};
    const calls = [];
    let skipped = false;
    const context = {
        self: {
            addEventListener: (type, callback) => { listeners[type] = callback; },
            skipWaiting: async () => { skipped = true; },
        },
        fetch: async (request, options) => {
            calls.push({ request, options });
            return { status: 500 };
        },
    };
    vm.runInNewContext(read("sw.js"), context);
    for (const mode of ["navigate", "same-origin"]) {
        let response;
        listeners.fetch({
            request: { mode },
            respondWith: (promise) => { response = promise; },
        });
        await response;
    }
    assert.equal(calls[0].options.cache, "no-cache");
    assert.equal(calls[1].options, undefined);
    let activation;
    listeners.message({
        data: { type: "rumo:activate" },
        waitUntil: (promise) => { activation = promise; },
    });
    await activation;
    assert.equal(skipped, true);
}

async function testExistingIsolationWorkerUpgrade() {
    let registration;
    const activations = [];
    let onStateChange;
    const installing = {
        state: "installing",
        addEventListener: (event, callback) => { onStateChange = callback; },
        postMessage: (message) => { activations.push(message.type); },
    };
    const window = { crossOriginIsolated: true };
    const context = {
        window, console,
        document: { currentScript: {
            src: "https://example.test/rumo/sw.js",
            getAttribute: () => null,
        } },
        navigator: { serviceWorker: {
            controller: {},
            register: async (url, options) => {
                registration = { url, scope: options.scope };
                return {
                    addEventListener() {},
                    installing,
                    waiting: { postMessage: (message) => { activations.push(message.type); } },
                };
            },
        } },
    };
    vm.runInNewContext(read("sw.js"), context);
    await window.rumoIsolationReady;
    assert.equal(registration.url, "https://example.test/rumo/sw.js");
    assert.equal(registration.scope, ".");
    installing.state = "installed";
    onStateChange();
    assert.deepEqual(activations, ["rumo:activate", "rumo:activate"]);
}

async function testDisplay(release, runtime, expected) {
    const html = read("index.html");
    const start = html.indexOf("async function init()");
    const end = html.indexOf('$("run").onclick', start);
    assert.ok(start !== -1 && end !== -1, "playground initialization not found");
    const elements = new Map();
    const element = (id) => {
        if (!elements.has(id)) elements.set(id, { disabled: true, textContent: "" });
        return elements.get(id);
    };
    let workerURL;
    const context = {
        URL,
        location: { href: "https://example.test/rumo/" },
        window: { rumoIsolationReady: Promise.resolve() },
        document: { querySelector: (selector) => ({
            content: selector.includes("rumo-build") ? "one" : release,
        }) },
        Rumo: { connect: async (url) => {
            workerURL = url;
            return { version: async () => runtime, modules: async () => [] };
        } },
        $: element,
        meta: element("meta"),
        rumo: null,
        refreshFiles: async () => {},
        startMonitor: () => {},
    };
    vm.runInNewContext(html.slice(start, end) + "\nthis.runInit = init;", context);
    await context.runInit();
    assert.equal(workerURL, "https://example.test/rumo/worker.js?build=one");
    assert.match(element("meta").textContent, expected);
    return element("run").disabled;
}

async function main() {
    await testCoordinatorIdentity();
    await testWorkerAssetURLs();
    await testNavigationRevalidation();
    await testExistingIsolationWorkerUpgrade();
    assert.equal(await testDisplay("v1.1.3", "1.1.3", /connected · rumo v1\.1\.3 ·/), false);
    assert.equal(await testDisplay("v1.2.3-rc.1+build.7", "1.2.3-rc.1+build.7", /rumo v1\.2\.3-rc\.1\+build\.7/), false);
    assert.equal(await testDisplay("v1.1.3", "1.1.2", /playground v1\.1\.3 loaded runtime 1\.1\.2/), true);
    assert.equal(await testDisplay("devel", "devel", /connected · rumo devel ·/), false);
    console.log("Playground version tests passed");
}

main().catch((err) => {
    console.error(err);
    process.exitCode = 1;
});
