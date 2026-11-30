// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { checkForUpdate, registerServiceWorker } from "./serviceWorker";

// A minimal fake of the registration API: enough to drive the update flow.
function fakeContainer(hasController: boolean) {
  const listeners: Record<string, () => void> = {};
  const regListeners: Record<string, () => void> = {};
  const workerListeners: Record<string, () => void> = {};
  const worker = {
    state: "installing",
    postMessage: vi.fn(),
    addEventListener: (t: string, f: () => void) => (workerListeners[t] = f),
  };
  const reg = {
    waiting: null as typeof worker | null,
    installing: worker as typeof worker | null,
    update: vi.fn(async () => undefined),
    addEventListener: (t: string, f: () => void) => (regListeners[t] = f),
  };
  const container = {
    controller: hasController ? {} : null,
    register: vi.fn(async () => reg),
    addEventListener: (t: string, f: () => void) => (listeners[t] = f),
  };
  return { container, reg, worker, fire: { updatefound: () => regListeners.updatefound?.(), state: () => workerListeners.statechange?.() } };
}

test("offers an update when a new worker is installed over a running one", async () => {
  const { container, worker, fire } = fakeContainer(true);
  const onUpdate = vi.fn();
  registerServiceWorker(onUpdate, container as unknown as ServiceWorkerContainer);
  await Promise.resolve();
  await Promise.resolve();
  const base = import.meta.env.BASE_URL; // "/agent/" in the build
  expect(container.register).toHaveBeenCalledWith(`${base}sw.js`, { scope: base });
  fire.updatefound();
  worker.state = "installed";
  fire.state();
  expect(onUpdate).toHaveBeenCalledOnce();
  onUpdate.mock.calls[0]![0]();
  expect(worker.postMessage).toHaveBeenCalledWith("skip-waiting");
});

test("the first install is not an update", async () => {
  const { container, worker, fire } = fakeContainer(false);
  const onUpdate = vi.fn();
  registerServiceWorker(onUpdate, container as unknown as ServiceWorkerContainer);
  await Promise.resolve();
  await Promise.resolve();
  fire.updatefound();
  worker.state = "installed";
  fire.state();
  expect(onUpdate).not.toHaveBeenCalled();
});

test("a manual check offers a waiting worker again", async () => {
  const { container, reg, worker } = fakeContainer(true);
  const onUpdate = vi.fn();
  registerServiceWorker(onUpdate, container as unknown as ServiceWorkerContainer);
  reg.installing = null;
  reg.waiting = worker;
  expect(await checkForUpdate()).toBe("available");
  expect(reg.update).toHaveBeenCalledOnce();
  // Once on registration (waiting from an earlier visit), once for the check.
  expect(onUpdate).toHaveBeenCalledTimes(2);
});

test("a manual check reports the current version and failures", async () => {
  const { container, reg } = fakeContainer(true);
  registerServiceWorker(vi.fn(), container as unknown as ServiceWorkerContainer);
  reg.installing = null;
  expect(await checkForUpdate()).toBe("current");
  reg.update.mockRejectedValueOnce(new Error("offline"));
  expect(await checkForUpdate()).toBe("failed");
});

test("a manual check reports a worker still downloading", async () => {
  const { container } = fakeContainer(true);
  registerServiceWorker(vi.fn(), container as unknown as ServiceWorkerContainer);
  expect(await checkForUpdate()).toBe("downloading");
});

test("without a service worker there is nothing to check", async () => {
  registerServiceWorker(vi.fn(), undefined);
  expect(await checkForUpdate()).toBe("unsupported");
});
