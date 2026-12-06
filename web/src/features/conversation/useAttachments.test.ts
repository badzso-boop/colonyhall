// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

import { act, renderHook, waitFor } from "@testing-library/react";
import { ApiError, uploadFile } from "@/shared/api";
import { useAttachments } from "./attachments";

vi.mock("@/shared/api", async (actual) => ({ ...(await actual<typeof import("@/shared/api")>()), uploadFile: vi.fn() }));
const upload = vi.mocked(uploadFile);

const file = (name: string) => new File(["x"], name);
type Pending = { resolve: (v: { id: string }) => void; reject: (e: unknown) => void; signal?: AbortSignal; progress: (p: number) => void };

/** Every upload waits until the test settles it. */
function pendingUploads(): Pending[] {
  const list: Pending[] = [];
  upload.mockImplementation(
    (_channel, _file, progress, signal) =>
      new Promise((resolve, reject) => list.push({ resolve: resolve as Pending["resolve"], reject, signal, progress })) as ReturnType<typeof uploadFile>,
  );
  return list;
}

afterEach(() => upload.mockReset());

test("files upload at once; sending waits for them and gets their ids", async () => {
  const ups = pendingUploads();
  const { result } = renderHook(() => useAttachments("ch1"));
  act(() => result.current.add([file("a.png"), file("b.txt")]));
  expect(upload).toHaveBeenCalledTimes(2);
  expect(upload.mock.calls[0]![0]).toBe("ch1");
  expect(result.current.busy).toBe(true);
  act(() => ups[0]!.progress(0.5));
  expect(result.current.items[0]!.progress).toBe(0.5);
  await act(async () => {
    ups[0]!.resolve({ id: "f1" });
    ups[1]!.resolve({ id: "f2" });
  });
  expect(result.current.busy).toBe(false);
  expect(result.current.fileIds).toEqual(["f1", "f2"]);
  act(() => result.current.add([]));
  expect(upload).toHaveBeenCalledTimes(2); // nothing to add
});

test("a failure is classified: too large, storage full, anything else; then retried", async () => {
  const ups = pendingUploads();
  const { result } = renderHook(() => useAttachments("ch1"));
  act(() => result.current.add([file("big.iso"), file("full.png"), file("x.txt")]));
  await act(async () => {
    ups[0]!.reject(new ApiError(413, undefined));
    ups[1]!.reject(new ApiError(507, { title: "full", used_bytes: 10, quota_bytes: 8 } as never));
    ups[2]!.reject(new Error("network"));
  });
  expect(result.current.items.map((i) => i.error)).toEqual(["too_large", "storage_full", "failed"]);
  expect(result.current.items[1]!.full).toEqual({ used: 10, quota: 8 });
  expect(result.current.failed).toBe(true);

  act(() => result.current.retry(result.current.items[2]!));
  expect(result.current.items[2]!.status).toBe("uploading");
  await act(async () => ups[3]!.resolve({ id: "f3" }));
  expect(result.current.items[2]!.fileId).toBe("f3");
});

test("removing a file aborts its upload, and an aborted upload is no error", async () => {
  const ups = pendingUploads();
  const { result } = renderHook(() => useAttachments("ch1"));
  act(() => result.current.add([file("a.png")]));
  const key = result.current.items[0]!.key;
  act(() => result.current.remove(key));
  expect(ups[0]!.signal?.aborted).toBe(true);
  await act(async () => ups[0]!.reject(new DOMException("aborted", "AbortError")));
  expect(result.current.items).toEqual([]);
});

test("a draft's uploads come back as done; clear empties the tray; unmounting aborts", async () => {
  const ups = pendingUploads();
  const { result, unmount } = renderHook(() => useAttachments("ch1"));
  act(() => result.current.restore([]));
  expect(result.current.items).toEqual([]);
  act(() => result.current.restore([{ id: "f9", name: "old.pdf", mime: "application/pdf", size: 1234 }]));
  expect(result.current.items[0]).toMatchObject({ status: "done", fileId: "f9", size: 1234 });
  expect(result.current.items[0]!.file.name).toBe("old.pdf");
  act(() => result.current.clear());
  expect(result.current.items).toEqual([]);
  act(() => result.current.add([file("late.png")]));
  unmount();
  await waitFor(() => expect(ups[0]!.signal?.aborted).toBe(true));
});
