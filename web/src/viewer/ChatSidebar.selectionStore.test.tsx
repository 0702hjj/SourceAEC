// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

// ChatSidebar 选中上下文 × 真实 viewer store：选中变化要能驱动侧栏提示与请求体。
// 本文件刻意不用 chatSidebarTestKit——它带 store mock，而这里要验的正是真实
// zustand 订阅（选中 → 侧栏重渲染 → 请求体带 selection）。
import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { render, screen, fireEvent, cleanup, act } from "@testing-library/react";
import { ChatSidebar } from "./ChatSidebar";
import { useViewerStore } from "./store";

const session = {
  chatSessionId: "c1",
  opencodeSessionId: "oc1",
  modelId: "m_1",
  title: "t",
  createdAt: "2026-08-06T00:00:00Z",
};

class MockEventSource {
  static instances: MockEventSource[] = [];
  closed = false;
  constructor(_url: string) {
    MockEventSource.instances.push(this);
  }
  addEventListener() {}
  removeEventListener() {}
  close() {
    this.closed = true;
  }
}

const envelope = (data: unknown) => JSON.stringify({ code: 0, message: "ok", data });

let fetchSpy: ReturnType<typeof vi.fn>;

beforeEach(() => {
  fetchSpy = vi.fn(async (url: string, init?: RequestInit) => {
    const u = String(url);
    if (u.endsWith("/messages") && init?.method === "POST")
      return new Response(envelope({ accepted: true }), { status: 200 });
    if (u.endsWith("/messages")) return new Response(envelope([]), { status: 200 });
    return new Response(envelope(null), { status: 200 });
  });
  vi.stubGlobal("fetch", fetchSpy);
  vi.stubGlobal("EventSource", MockEventSource);
  const store: Record<string, string> = {};
  vi.stubGlobal("localStorage", {
    getItem: (k: string) => store[k] ?? null,
    setItem: (k: string, v: string) => { store[k] = String(v); },
    removeItem: (k: string) => { delete store[k]; },
    clear: () => { for (const k of Object.keys(store)) delete store[k]; },
  });
  Element.prototype.scrollIntoView = vi.fn();
  useViewerStore.setState({ selectedId: null, chatOpen: true });
});

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  useViewerStore.setState({ selectedId: null });
});

describe("ChatSidebar 选中上下文（真实 store）", () => {
  it("选中后提示出现，发送时请求体带 selection", async () => {
    render(<ChatSidebar session={session} modelId="m_1" modelKind="ifc" viewer="xeokit" />);
    expect(screen.queryByTestId("chat-selection-context")).toBeNull();
    act(() => {
      useViewerStore.getState().setSelected("0AbC1234");
    });
    expect((await screen.findByTestId("chat-selection-context")).textContent).toContain("0AbC1234");

    fireEvent.change(screen.getByPlaceholderText("描述修改需求…"), { target: { value: "改一下" } });
    fireEvent.click(screen.getByText("发送"));
    const post = (fetchSpy.mock.calls as unknown as [string, RequestInit | undefined][])
      .find(([u, i]) => u.endsWith("/messages") && i?.method === "POST");
    expect(post).toBeTruthy();
    expect(JSON.parse(post![1]!.body as string)).toEqual({
      text: "改一下",
      selection: { modelId: "m_1", kind: "ifc", viewer: "xeokit", entityId: "0AbC1234" },
    });
  });

  it("取消选中后提示消失，请求体不再带 selection", async () => {
    render(<ChatSidebar session={session} modelId="m_1" modelKind="ifc" viewer="xeokit" />);
    act(() => {
      useViewerStore.getState().setSelected("0AbC1234");
    });
    expect(await screen.findByTestId("chat-selection-context")).toBeTruthy();
    act(() => {
      useViewerStore.getState().setSelected(null);
    });
    expect(screen.queryByTestId("chat-selection-context")).toBeNull();

    fireEvent.change(screen.getByPlaceholderText("描述修改需求…"), { target: { value: "改一下" } });
    fireEvent.click(screen.getByText("发送"));
    const post = (fetchSpy.mock.calls as unknown as [string, RequestInit | undefined][])
      .find(([u, i]) => u.endsWith("/messages") && i?.method === "POST");
    expect(JSON.parse(post![1]!.body as string)).toEqual({ text: "改一下" });
  });
});
