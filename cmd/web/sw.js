/*! coi-serviceworker v0.1.7 - Guido Zuidhof and contributors, licensed under MIT */
/*! mini-coi - Andrea Giammarchi and contributors, licensed under MIT */
(() => {
    if (typeof document !== "undefined") {
        if (window.crossOriginIsolated) {
            window.rumoIsolationReady = Promise.resolve();
            return;
        }
        if (!("serviceWorker" in navigator)) {
            window.rumoIsolationReady = Promise.reject(new Error(
                "Cross-origin isolation requires service worker support and a secure context."
            ));
            return;
        }

        const script = document.currentScript;
        window.rumoIsolationReady = new Promise((resolve, reject) => {
            const timeout = setTimeout(() => reject(new Error(
                "Cross-origin isolation timed out while starting the service worker."
            )), 15000);
            let reloading = false;
            const reload = () => {
                if (!reloading) {
                    reloading = true;
                    location.reload();
                }
            };
            if (navigator.serviceWorker.controller) {
                clearTimeout(timeout);
                reject(new Error("Service worker controls the page but cross-origin isolation is unavailable."));
                return;
            }
            navigator.serviceWorker.addEventListener("controllerchange", reload, { once: true });
            navigator.serviceWorker.register(script.src, {
                scope: script.getAttribute("scope") || ".",
            }).then((registration) => {
                if (registration.active && !navigator.serviceWorker.controller) reload();
            }).catch((err) => {
                clearTimeout(timeout);
                reject(new Error("Failed to enable cross-origin isolation: " + err.message));
            });
        });
        return;
    }

    self.addEventListener("install", (event) => event.waitUntil(self.skipWaiting()));
    self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));
    self.addEventListener("fetch", (event) => {
        const request = event.request;
        if (request.cache === "only-if-cached" && request.mode !== "same-origin") return;
        event.respondWith(fetch(request).then((response) => {
            if (!response.status || response.status > 399) return response;
            const headers = new Headers(response.headers);
            headers.set("Cross-Origin-Opener-Policy", "same-origin");
            headers.set("Cross-Origin-Embedder-Policy", "require-corp");
            headers.set("Cross-Origin-Resource-Policy", "cross-origin");
            const body = [204, 205, 304].includes(response.status) ? null : response.body;
            return new Response(body, {
                status: response.status,
                statusText: response.statusText,
                headers,
            });
        }));
    });
})();
