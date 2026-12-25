// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

// DesignPanel notebook 缓存摘要场景：试跑/保存/回滚的摘要显示与清空、切换模型清空。
// 注意 import 顺序：kit（内含 @/api/client 的 vi.mock）必须先于 ./DesignPanel 求值。
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";
import { useViewerStore } from "./store";
import { api, bindStoreReset, notebook, scriptText, setupDesignPanelSuite } from "./designPanelTestKit";

import { DesignPanel } from "./DesignPanel";

bindStoreReset(() => useViewerStore.setState({ pendingModelReload: false, scriptJump: null }));
setupDesignPanelSuite();

describe("DesignPanel notebook 缓存摘要", () => {
  it("试跑结果带 notebook 摘要时显示适配器与 cell 计数", async () => {
    api.runScript.mockResolvedValue({ modelId: "m_1", ok: true, notebook });
    render(<DesignPanel modelId="m_1" />);
    await screen.findByText("暂存 2/10");
    expect(screen.queryByTestId("notebook-summary")).toBeNull();

    fireEvent.click(screen.getByText("试跑"));
    const row = await screen.findByTestId("notebook-summary");
    expect(row.textContent).toContain("simplecadapi-v2");
    expect(row.textContent).toContain("restored");
    // 显示的是本次运行的适配器，不是缓存包格式策略
    expect(row.textContent).not.toContain("simplecadapi-v1");
    expect(screen.getByText(/缓存命中 2 · 重跑 1 · 跳过 0/)).toBeTruthy();
  });

  it("保存大版本的结果摘要同样显示；没有摘要的执行清空该行", async () => {
    api.saveScript.mockResolvedValue({ modelId: "m_1", version: "v3", staged: 0, notebook });
    render(<DesignPanel modelId="m_1" />);
    await screen.findByText("暂存 2/10");

    fireEvent.click(screen.getByText("保存大版本"));
    expect(await screen.findByTestId("notebook-summary")).toBeTruthy();

    // 下一次执行没有 notebook 摘要 → 清空缓存行
    api.runScript.mockResolvedValue({ modelId: "m_1", ok: true });
    await waitFor(() => expect((screen.getByText("试跑") as HTMLButtonElement).disabled).toBe(false));
    fireEvent.click(screen.getByText("试跑"));
    await waitFor(() => expect(screen.queryByTestId("notebook-summary")).toBeNull());
  });

  it("切换模型清空缓存摘要（不显示上一个模型的结果）", async () => {
    api.runScript.mockResolvedValue({ modelId: "m_1", ok: true, notebook });
    const view = render(<DesignPanel modelId="m_1" />);
    await screen.findByText("暂存 2/10");
    fireEvent.click(screen.getByText("试跑"));
    expect(await screen.findByTestId("notebook-summary")).toBeTruthy();

    view.rerender(<DesignPanel modelId="m_2" />);
    await waitFor(() => expect(screen.queryByTestId("notebook-summary")).toBeNull());
  });

  it("模型切换后才返回的执行结果不写入摘要", async () => {
    let resolveRun: (value: unknown) => void = () => {};
    api.runScript.mockReturnValue(new Promise((resolve) => { resolveRun = resolve; }));
    const view = render(<DesignPanel modelId="m_1" />);
    await screen.findByText("暂存 2/10");
    fireEvent.click(screen.getByText("试跑"));

    // 执行仍在飞行中就切换模型
    view.rerender(<DesignPanel modelId="m_2" />);
    await act(async () => {
      resolveRun({ modelId: "m_1", ok: true, notebook });
    });
    await waitFor(() => expect(screen.queryByTestId("notebook-summary")).toBeNull());
  });
});

describe("DesignPanel 回滚的 notebook 缓存摘要", () => {
  let confirmSpy: ReturnType<typeof vi.spyOn>;
  beforeEach(() => {
    confirmSpy = vi.spyOn(window, "confirm").mockReturnValue(true);
  });
  afterEach(() => {
    confirmSpy.mockRestore();
  });

  it("回滚结果带 notebook 摘要时更新缓存行", async () => {
    api.rollbackScript.mockResolvedValue({ modelId: "m_1", version: "v1", script: scriptText, notebook });
    render(<DesignPanel modelId="m_1" />);
    await screen.findByText("大版本对比");
    fireEvent.click(screen.getByTestId("rollback-v1"));
    const row = await screen.findByTestId("notebook-summary");
    expect(row.textContent).toContain("simplecadapi-v2");
    expect(screen.getByText(/缓存命中 2 · 重跑 1 · 跳过 0/)).toBeTruthy();
  });

  it("回滚结果没有 notebook 摘要时清空缓存行", async () => {
    api.runScript.mockResolvedValue({ modelId: "m_1", ok: true, notebook });
    render(<DesignPanel modelId="m_1" />);
    await screen.findByText("大版本对比");
    fireEvent.click(screen.getByText("试跑"));
    expect(await screen.findByTestId("notebook-summary")).toBeTruthy();

    api.rollbackScript.mockResolvedValue({ modelId: "m_1", version: "v1", script: scriptText });
    fireEvent.click(screen.getByTestId("rollback-v1"));
    await waitFor(() => expect(screen.queryByTestId("notebook-summary")).toBeNull());
  });
});
