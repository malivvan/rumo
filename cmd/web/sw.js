/*! coi-serviceworker v0.1.7 - Guido Zuidhof and contributors, licensed under MIT */
/*! mini-coi - Andrea Giammarchi and contributors, licensed under MIT */
(() => {
    if (typeof document !== "undefined") {
        if (window.crossOriginIsolated) return;
        if (!("serviceWorker" in navigator)) {
            console.warn("Cross-origin isolation requires service worker support and a secure context.");
            return;
        }

        const script = document.currentScript;
        let reloading = false;
        const reload = () => {
            if (!reloading && !window.crossOriginIsolated) {
                reloading = true;
                location.reload();
            }
        };
        navigator.serviceWorker.addEventListener("controllerchange", reload);
        navigator.serviceWorker.register(script.src, {
            scope: script.getAttribute("scope") || ".",
        }).then((registration) => {
            if (registration.active && !navigator.serviceWorker.controller) reload();
        }).catch((err) => {
            console.error("Failed to enable cross-origin isolation:", err);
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
