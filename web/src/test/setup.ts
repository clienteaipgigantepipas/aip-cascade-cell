import "@testing-library/jest-dom/vitest";
import "fake-indexeddb/auto";

import { cleanup } from "@testing-library/react";
import { IDBFactory } from "fake-indexeddb";
import { afterEach, beforeEach, vi } from "vitest";

import { fecharBanco } from "@/lib/fila/db";

let contador = 0;
URL.createObjectURL = vi.fn(() => `blob:teste/${++contador}`);
URL.revokeObjectURL = vi.fn();

beforeEach(async () => {
  await fecharBanco();
  globalThis.indexedDB = new IDBFactory();
  if (typeof window !== "undefined") {
    window.localStorage.clear();
    Object.defineProperty(navigator, "onLine", { configurable: true, value: true });
  }
});

afterEach(() => {
  if (typeof document !== "undefined") cleanup();
  vi.unstubAllGlobals();
  vi.unstubAllEnvs();
  vi.restoreAllMocks();
});
