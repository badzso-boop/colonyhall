// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

/** The outcome of a manual update check (the "Frissítés keresése" menu item). */
export type UpdateCheck = "available" | "downloading" | "current" | "failed" | "unsupported";

// Set by registerServiceWorker, used by checkForUpdate.
let registration: Promise<ServiceWorkerRegistration> | undefined;
let offerUpdate: ((worker: ServiceWorker) => void) | undefined;

/**
 * Registers the service worker (production builds only) and calls onUpdate
 * when a new version is installed and waiting. The page never reloads by
 * itself: activate() is called from the "Frissítés" toast action.
 */
export function registerServiceWorker(onUpdate: (activate: () => void) => void, sw: ServiceWorkerContainer | undefined = navigator.serviceWorker): void {
  registration = undefined;
  offerUpdate = undefined;
  if (!sw) return;
  let reloading = false;
  sw.addEventListener("controllerchange", () => {
    if (reloading) return;
    reloading = true;
    window.location.reload();
  });
  // Only with an existing controller: the first install is not an update.
  const offer = (worker: ServiceWorker) => {
    if (sw.controller) onUpdate(() => worker.postMessage("skip-waiting"));
  };
  offerUpdate = offer;
  registration = sw.register(`${import.meta.env.BASE_URL}sw.js`, { scope: import.meta.env.BASE_URL });
  void registration.then((reg) => {
    // A worker already waiting from an earlier visit.
    if (reg.waiting) offer(reg.waiting);
    reg.addEventListener("updatefound", () => {
      const worker = reg.installing;
      if (!worker) return;
      worker.addEventListener("statechange", () => {
        if (worker.state === "installed") offer(worker);
      });
    });
  });
}

/**
 * Asks the server for a newer service worker now. An app added to the home
 * screen is resumed rather than reloaded, so the browser's own check (on
 * navigation, at most daily) rarely runs there. A waiting worker is offered
 * again; one still installing is offered by the updatefound listener.
 */
export async function checkForUpdate(): Promise<UpdateCheck> {
  if (!registration) return "unsupported";
  try {
    const reg = await registration;
    await reg.update();
    if (reg.waiting) {
      offerUpdate?.(reg.waiting);
      return "available";
    }
    return reg.installing ? "downloading" : "current";
  } catch {
    return "failed";
  }
}
