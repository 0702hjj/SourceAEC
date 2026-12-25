// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

// ViewerPage 选中上下文对接：ChatSidebar 收到当前模型 id / kind / 引擎；
// 换模型或换 IFC 引擎时清空 viewer store 的选中（旧选中不串到新上下文）。
import { describe, it, expect, beforeEach, afterEach, vi } from "vitest";
import { cleanup, render, act, screen } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useNavigate } from "react-router-dom";
import type { ReactNode } from "react";

vi.mock("@/viewer/ViewerContext", () => ({
  ViewerProvider: ({ children }: { children?: ReactNode }) => (
    <div data-testid="viewer-provider">{children}</div>
  ),
}));
vi.mock("@/viewer/Toolbar", () => ({ Toolbar: () => null }));
vi.mock("@/viewer/ModelTreePanel", () => ({ ModelTreePanel: () => null }));
vi.mock("@/viewer/PropertyPanel", () => ({ PropertyPanel: () => null }));
vi.mock("@/viewer/IssuePanel", () => ({ IssuePanel: () => null }));
vi.mock("@/viewer/DiffPanel", () => ({ DiffPanel: () => null }));
vi.mock("@/viewer/DesignPanel", () => ({ DesignPanel: () => null }));
vi.mock("@/viewer/ChatSidebar", () => ({
  ChatSidebar: ({
    modelId,
    modelKind,
    viewer,
  }: {
    modelId?: string;
    modelKind?: string;
    viewer?: string;
  }) => (
    <div
      data-testid="chat-sidebar"
      data-model-id={modelId}
      data-kind={modelKind}
      data-viewer={viewer}
    />
  ),
}));
vi.mock("@/dxfviewer/DxfViewer", () => ({ default: () => <div data-testid="dxf-viewer" /> }));
vi.mock("@/ifcviewer/IfcLiteViewer", () => ({ default: () => <div data-testid="ifc-lite-viewer" /> }));

const api = vi.hoisted(() => ({
  fetchModel: vi.fn(),
  createChatSession: vi.fn(),
  createChatSessionByProject: vi.fn(),
  listChatSessions: vi.fn(() => Promise.resolve([])),
  fetchOverrides: vi.fn(() => Promise.resolve({})),
}));
vi.mock("@/api/client", () => api);

import ViewerPage from "./ViewerPage";
import { useViewerStore } from "@/viewer/store";

const model = (kind: string, id = "m_1") => ({
  id,
  name: "m",
  size: 1,
  status: "ready",
  kind,
  createdAt: "2026-07-29T00:00:00Z",
  error: "",
});

// 路由跳转按钮：用于模拟换模型（/view/m_1 → /view/m_2）
function Nav() {
  const navigate = useNavigate();
  return <button onClick={() => navigate("/view/m_2")}>go</button>;
}

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/view/m_1"]}>
      <Nav />
      <Routes>
        <Route path="/view/:id" element={<ViewerPage />} />
      </Routes>
    </MemoryRouter>
  );
}

function sidebar() {
  return screen.getByTestId("chat-sidebar");
}

describe("ViewerPage 选中上下文对接", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.clearAllMocks();
    localStorage.clear();
    api.createChatSession.mockResolvedValue({
      chatSessionId: "c1",
      opencodeSessionId: "oc1",
      modelId: "m_1",
      title: "t",
      createdAt: "2026-08-06T00:00:00Z",
    });
    useViewerStore.setState({ selectedId: null });
  });
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    localStorage.clear();
    useViewerStore.setState({ selectedId: null });
  });

  it("ifc 模型：ChatSidebar 收到 modelId / kind / 当前引擎（xeokit）", async () => {
    api.fetchModel.mockResolvedValue(model("ifc"));
    renderPage();
    await act(async () => {});
    expect(sidebar().getAttribute("data-model-id")).toBe("m_1");
    expect(sidebar().getAttribute("data-kind")).toBe("ifc");
    expect(sidebar().getAttribute("data-viewer")).toBe("xeokit");
  });

  it("web-ifc 引擎：ChatSidebar 收到的 viewer=webifc", async () => {
    localStorage.setItem("viewerEngine", "webifc");
    api.fetchModel.mockResolvedValue(model("ifc"));
    renderPage();
    await act(async () => {});
    expect(sidebar().getAttribute("data-viewer")).toBe("webifc");
  });

  it("dxf 模型：kind=dxf 且 viewer=dxf（不受 ifc 引擎偏好影响）", async () => {
    localStorage.setItem("viewerEngine", "webifc");
    api.fetchModel.mockResolvedValue(model("dxf"));
    renderPage();
    await act(async () => {});
    expect(sidebar().getAttribute("data-kind")).toBe("dxf");
    expect(sidebar().getAttribute("data-viewer")).toBe("dxf");
  });

  it("切换 IFC 引擎时清空当前选中（engineId 语义变了）", async () => {
    api.fetchModel.mockResolvedValue(model("ifc"));
    renderPage();
    await act(async () => {});
    act(() => useViewerStore.getState().setSelected("0AbC1234"));
    expect(useViewerStore.getState().selectedId).toBe("0AbC1234");
    const btn = screen.getByRole("button", { name: "web-ifc 引擎" });
    await act(async () => {
      btn.click();
    });
    expect(useViewerStore.getState().selectedId).toBeNull();
    expect(sidebar().getAttribute("data-viewer")).toBe("webifc");
  });

  it("换模型时清空当前选中（旧模型的选中不串到新模型）", async () => {
    api.fetchModel.mockResolvedValue(model("ifc"));
    renderPage();
    await act(async () => {});
    act(() => useViewerStore.getState().setSelected("0AbC1234"));
    const nav = screen.getByText("go");
    await act(async () => {
      nav.click();
    });
    expect(useViewerStore.getState().selectedId).toBeNull();
    expect(sidebar().getAttribute("data-model-id")).toBe("m_2");
  });

  it("同一模型内不因状态轮询清空选中", async () => {
    api.fetchModel.mockResolvedValue(model("ifc"));
    renderPage();
    await act(async () => {});
    act(() => useViewerStore.getState().setSelected("0AbC1234"));
    await act(async () => {
      vi.advanceTimersByTime(6000);
    });
    expect(useViewerStore.getState().selectedId).toBe("0AbC1234");
  });
});
