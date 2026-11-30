// rumo.js - page-side wrapper. Each top-level VM runs in its own dedicated
// SharedWorker (named "rumo-vm-<id>") so that every active rumo VM appears
// as a separate worker in DevTools and as a distinct row in the live monitor.
// A coordinator SharedWorker holds the in-memory filesystem, routine registry,
// and lifecycle bus, shared by tabs using the same worker URL. Versioned URLs
// use distinct coordinators so an old tab cannot serve an outdated runtime.
//
// Architecture
//
//   page.js
//     │
//     ├──► rumo-coordinator   (1 SharedWorker, owns FS + monitor registry)
//     │
//     ├──► rumo-vm-A          (1 SharedWorker per VM run; streams output)
//     ├──► rumo-vm-B
//     └──► rumo-vm-C
//
// Lifecycle for every VM created via rumo.run / runCompiled / spawn:
//   1. ask coordinator for a fresh routine id (`routine.register`)
//   2. fetch the FS snapshot (`fs.snapshot`)
//   3. create `new SharedWorker(workerURL, "rumo-vm-<id>")`
//   4. forward output chunks to onOutput AND to the coordinator
//      (`routine.update`) so monitor byte counts stay live
//   5. on done → `routine.done` → coordinator promotes the row to the
//      "done"/"error" state so it's visible to every other tab too

(function (root) {
    "use strict";

    const COORD_NAME = "rumo-coordinator";
    const STARTUP_TIMEOUT_MS = 30000;

    // -----------------------------------------------------------------------
    // PortClient - request/response over a SharedWorker MessagePort
    // -----------------------------------------------------------------------
    class PortClient {
        constructor(port, worker) {
            this.port = port;
            this._next = 1;
            this._pending = new Map();
            this._listeners = [];
            this._readyResolve = null;
            this._readyReject = null;
            this._error = null;
            this.ready = new Promise((resolve, reject) => {
                this._readyResolve = resolve;
                this._readyReject = reject;
            });
            this._startupTimer = setTimeout(() => {
                this._fail(new Error("rumo: worker startup timed out"));
            }, STARTUP_TIMEOUT_MS);
            port.onmessage = (e) => this._dispatch(e.data);
            port.onmessageerror = () => this._fail(new Error("rumo: worker message could not be decoded"));
            worker.addEventListener("error", (e) => this._fail(new Error(e.message || "rumo: worker failed")));
            port.start();
        }
        _fail(err) {
            if (this._error) return;
            this._error = err;
            clearTimeout(this._startupTimer);
            if (this._readyReject) this._readyReject(err);
            this._readyResolve = this._readyReject = null;
            for (const p of this._pending.values()) p.reject(err);
            this._pending.clear();
            this.port.close();
        }
        _dispatch(msg) {
            if (!msg) return;
            if (msg.type === "startup-error") {
                this._fail(new Error(msg.error));
                return;
            }
            if (msg.type === "ready") {
                if (this._readyResolve) {
                    clearTimeout(this._startupTimer);
                    this._readyResolve(msg);
                    this._readyResolve = this._readyReject = null;
                }
                return;
            }
            if (msg.id !== undefined && this._pending.has(msg.id)) {
                const p = this._pending.get(msg.id);
                this._pending.delete(msg.id);
                if (msg.error !== undefined && msg.error !== null) {
                    p.reject(new Error(msg.error));
                } else {
                    p.resolve(msg.result);
                }
                return;
            }
            for (const l of this._listeners) l(msg);
        }
        listen(fn) { this._listeners.push(fn); return () => {
            const i = this._listeners.indexOf(fn);
            if (i !== -1) this._listeners.splice(i, 1);
        }; }
        call(op, payload) {
            return new Promise((resolve, reject) => {
                if (this._error) return reject(this._error);
                const id = this._next++;
                this._pending.set(id, { resolve, reject });
                try {
                    this.port.postMessage(Object.assign({ id, op }, payload || {}));
                } catch (err) {
                    this._pending.delete(id);
                    reject(err);
                }
            });
        }
        post(msg) { this.port.postMessage(msg); }
    }

    function encode(v) {
        if (v === null || v === undefined) return new Uint8Array(0);
        if (v instanceof Uint8Array) return v;
        if (v instanceof ArrayBuffer) return new Uint8Array(v);
        if (typeof v === "string") return new TextEncoder().encode(v);
        throw new TypeError("rumo: expected string, Uint8Array, or ArrayBuffer");
    }

    // -----------------------------------------------------------------------
    // Rumo client
    // -----------------------------------------------------------------------
    class Rumo {
        constructor(workerURL) {
            this._workerURL = workerURL || "./worker.js";
            const worker = new URL(this._workerURL, root.location.href);
            const coordName = worker.search ? COORD_NAME + ":" + worker.href : COORD_NAME;
            const coord = new SharedWorker(this._workerURL, coordName);
            this._coordSW = coord;
            this._coord = new PortClient(coord.port, coord);
            this.ready = this._coord.ready;

            this._monitorSubs = [];
            this._coord.listen((msg) => {
                if (msg.type === "routine:spawned" || msg.type === "routine:done") {
                    for (const cb of this._monitorSubs) {
                        try { cb(msg); } catch (err) { console.error(err); }
                    }
                }
            });
        }

        // ── meta ────────────────────────────────────────────────────────────
        version() { return this._coord.call("version"); }
        commit()  { return this._coord.call("commit"); }
        modules() { return this._coord.call("modules"); }
        exports() { return this._coord.call("exports"); }

        compile(source, path) {
            return this._coord.call("compile", { source: encode(source), path: path || "" });
        }

        // ── per-VM execution (each in its own SharedWorker) ────────────────
        async _runInWorker(kind, body, opts) {
            opts = opts || {};
            // 1) register routine in coordinator (assigns id)
            const workerName = "rumo-vm-" + Math.random().toString(36).slice(2, 10);
            const routineId = await this._coord.call("routine.register", {
                kind,
                name: opts.path || opts.name || (kind + ".rumo"),
                workerName,
            });
            let fsSnap, sw, vm;
            try {
                // Snapshot the shared FS and start a dedicated VM worker.
                fsSnap = await this._coord.call("fs.snapshot");
                sw = new SharedWorker(this._workerURL, workerName);
                vm = new PortClient(sw.port, sw);
                await vm.ready;
            } catch (err) {
                try {
                    await this._coord.call("routine.done", {
                        routineId, error: "vm-host failed to start: " + err.message,
                    });
                } catch (reportErr) {
                    console.error("rumo: failed to report worker startup failure", reportErr);
                } finally {
                    if (sw) sw.port.close();
                }
                throw err;
            }

            // forward output chunks to onOutput and to coordinator (byte counter)
            let bytes = 0;
            const removeListener = vm.listen((msg) => {
                if (msg.type === "output") {
                    bytes += (msg.bytes !== undefined ? msg.bytes : 0);
                    if (opts.onOutput) {
                        try { opts.onOutput(msg.chunk); } catch (e) { console.error(e); }
                    }
                    // best-effort byte-count update; intentionally not awaited
                    this._coord.call("routine.update", { routineId, bytes })
                        .catch((err) => console.error("rumo: routine update failed", err));
                }
            });

            const op = body.bytecode ? "runVMCompiled" : "runVM";
            const payload = Object.assign({}, body, {
                args: opts.args || [],
                stdin: opts.stdin || "",
                fs: fsSnap,
                path: opts.path || "",
            });

            const handle = {
                id: routineId,
                workerName,
                _vm: vm,
                _sw: sw,
                _bytes: () => bytes,
            };

            const donePromise = vm.call(op, payload).then((result) => {
                removeListener();
                this._coord.call("routine.done", {
                    routineId,
                    error: result.error,
                }).catch((err) => console.error("rumo: routine completion update failed", err));
                // close port so the SharedWorker terminates if no one else is connected
                try { sw.port.close(); } catch (_) {}
                return result;
            }).catch(async (err) => {
                removeListener();
                await this._coord.call("routine.done", { routineId, error: err.message });
                try { sw.port.close(); } catch (_) {}
                throw err;
            });

            handle.done = donePromise;
            handle.cancel = () => { try { vm.post({ op: "cancel" }); } catch (_) {} };
            return handle;
        }

        async run(source, opts) {
            const handle = await this._runInWorker("run", { source: encode(source) }, opts);
            handle.done.cancel = handle.cancel;
            handle.done.id = handle.id;
            return handle.done;
        }

        async runCompiled(bytes, opts) {
            const handle = await this._runInWorker("runCompiled", { bytecode: bytes }, opts);
            handle.done.cancel = handle.cancel;
            handle.done.id = handle.id;
            return handle.done;
        }

        async spawn(source, opts) {
            opts = opts || {};
            const h = await this._runInWorker("spawn", { source: encode(source) }, opts);
            return {
                id: h.id,
                workerName: h.workerName,
                cancel: () => h.cancel(),
                done: h.done,
                result: () => h.done,
                wait: (seconds) => (seconds == null || seconds < 0) ? h.done.then(() => true) : Promise.race([
                    h.done.then(() => true),
                    new Promise((r) => setTimeout(() => r(false), seconds * 1000)),
                ]),
                bytes: () => h._bytes(),
                onOutput: (cb) => { /* callback set via spawn opts.onOutput */
                    console.warn("rumo: pass onOutput in spawn(opts), not after");
                    if (typeof cb === "function") opts.onOutput = cb;
                },
            };
        }

        // ── monitor / registry (coordinator-backed, shared across tabs) ────
        routines()      { return this._coord.call("routines.list"); }
        pruneRoutines() { return this._coord.call("routines.prune"); }
        subscribe(cb) {
            this._monitorSubs.push(cb);
            // ask coordinator to push lifecycle messages on this port
            if (!this._monitorActive) {
                this._monitorActive = true;
                this._coord.call("monitor.subscribe").catch((err) => {
                    this._monitorActive = false;
                    console.error("rumo: monitor subscription failed", err);
                });
            }
            return () => {
                const i = this._monitorSubs.indexOf(cb);
                if (i !== -1) this._monitorSubs.splice(i, 1);
            };
        }
        monitor(render, intervalMs) {
            const period = typeof intervalMs === "number" ? intervalMs : 500;
            let stopped = false;
            const tick = async () => {
                if (stopped) return;
                try { render(await this.routines()); } catch (err) { console.error("rumo: monitor failed", err); }
                if (!stopped) setTimeout(tick, period);
            };
            tick();
            return () => { stopped = true; };
        }

        // ── shared filesystem ──────────────────────────────────────────────
        get fs() {
            const c = this._coord;
            return {
                put:    (path, content) => c.call("fs.put", { path, content: encode(content) }),
                get:    (path)          => c.call("fs.get", { path }),
                list:   ()              => c.call("fs.list"),
                delete: (path)          => c.call("fs.delete", { path }),
                clear:  ()              => c.call("fs.clear"),
            };
        }
    }

    async function connect(workerURL) {
        const r = new Rumo(workerURL);
        await r.ready;
        return r;
    }

    root.Rumo = { connect };
})(typeof window !== "undefined" ? window : self);
