// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

// DesignPanel 测试共享 kit：API mock / 固定夹具 / 公共装置。
// 注意 import 顺序：kit（内含 @/api/client 的 vi.mock）必须先于 ./DesignPanel 求值，
// 否则真实 client 会抢先加载进模块缓存。
import { beforeEach, afterEach, vi } from "vitest";
import { cleanup } from "@testing-library/react";

// 注：不能用 vi.hoisted（vitest 不允许导出 hoisted 变量）；factory 经嵌套箭头
// 惰性读取 api，mock 注册早于本模块体执行也无 TDZ 问题。
export const api = {
  fetchScript: vi.fn(),
  fetchScriptParams: vi.fn(),
  fetchScriptVersions: vi.fn(),
  stageScript: vi.fn(),
  stageScriptParams: vi.fn(),
  scriptUndo: vi.fn(),
  scriptRedo: vi.fn(),
  discardScript: vi.fn(),
  runScript: vi.fn(),
  saveScript: vi.fn(),
  rollbackScript: vi.fn(),
  postScriptDiff: vi.fn(),
  fetchStagingDiff: vi.fn(),
};
vi.mock("@/api/client", () => api);

export const scriptText = 'PARAMS = {\n    "wall_t": 0.2,\n}\n';
export const scriptState = {
  modelId: "m_1",
  script: scriptText,
  staged: 2,
  canUndo: true,
  canRedo: false,
  maxSteps: 10,
};
export const params = {
  wall_t: 0.2,
  name: "demo",
  flat: true,
  axis: [0, 0],
  frame: { storeys: 2 },
};
export const versions = {
  modelId: "m_1",
  scripts: [
    { version: "v1", createdAt: "t1", note: "" },
    { version: "v2", createdAt: "t2", note: "n2" },
  ],
  versions: [{ version: "v1", createdAt: "t1" }],
};
export const stagingDiff = {
  from: 1,
  to: 2,
  text_diff: "--- step1\n+++ step2\n-wall_t = 0.2\n+wall_t = 0.3\n",
  params_changes: [{ key: "wall_t", action: "modified", old: 0.2, new: 0.3 }],
  stats: { added: 1, removed: 1 },
};
export const bigDiff = {
  base: "v1",
  target: "v2",
  engine: "script",
  text_diff: "@@ v1 -> v2 @@\n",
  params_changes: [{ key: "name", action: "modified", old: "a", new: "b" }],
  stats: { added: 1, removed: 0 },
};
// notebook 缓存摘要：适配器/缓存状态/cell 计数（与构建记录里的 notebook 对象一致）。
export const notebook = {
  adapter: "simplecadapi-v2",
  policy: "simplecadapi-v1",
  status: "restored",
  cells: { ran: 1, cached: 2, skipped: 0 },
  notebooks: [
    {
      path: "skill-work/part.py",
      sha256: "a".repeat(64),
      definition: `sha256:${"b".repeat(64)}`,
    },
  ],
  reportHash: "c".repeat(64),
};

// store 复位由测试文件注入：kit 不能静态 import ./store——store 依赖 @/api/client，
// 会在 api mock 工厂首次调用前触发它（api 尚未初始化，TDZ）。
let storeReset: (() => void) | null = null;

export function bindStoreReset(reset: () => void) {
  storeReset = reset;
}

// setup 复位全部 mock 与固定响应：每个用例从同一初始状态开始。
export function setup(opts?: {
  state?: unknown;
  params?: unknown;
  versions?: unknown;
  scriptError?: Error;
  paramsError?: Error;
}) {
  vi.clearAllMocks();
  storeReset?.();
  if (opts?.scriptError) api.fetchScript.mockRejectedValue(opts.scriptError);
  else api.fetchScript.mockResolvedValue(opts?.state ?? scriptState);
  if (opts?.paramsError) api.fetchScriptParams.mockRejectedValue(opts.paramsError);
  else api.fetchScriptParams.mockResolvedValue({ modelId: "m_1", params: opts?.params ?? params });
  api.fetchScriptVersions.mockResolvedValue(opts?.versions ?? versions);
  api.stageScriptParams.mockResolvedValue({ modelId: "m_1", staged: 3, canUndo: true, canRedo: false });
  api.stageScript.mockResolvedValue({ modelId: "m_1", staged: 3, canUndo: true, canRedo: false });
  api.scriptUndo.mockResolvedValue({ modelId: "m_1", script: scriptText, canRedo: true });
  api.scriptRedo.mockResolvedValue({ modelId: "m_1", script: scriptText, canUndo: true });
  api.discardScript.mockResolvedValue({ modelId: "m_1", discarded: 2, script: scriptText });
  api.runScript.mockResolvedValue({ modelId: "m_1", ok: true });
  api.saveScript.mockResolvedValue({ modelId: "m_1", version: "v3", staged: 0 });
  api.rollbackScript.mockResolvedValue({ modelId: "m_1", version: "v1", script: scriptText });
  api.postScriptDiff.mockResolvedValue(bigDiff);
  api.fetchStagingDiff.mockResolvedValue(stagingDiff);
}

// 每个 DesignPanel 测试文件的公共装置：复位 mock、桩 scrollIntoView、清理渲染。
export function setupDesignPanelSuite() {
  beforeEach(() => {
    Element.prototype.scrollIntoView = vi.fn();
    setup();
  });
  afterEach(cleanup);
}
