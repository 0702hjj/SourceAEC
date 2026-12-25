// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

// ChatSidebar 选中上下文场景：消息体附带 selection / 不附带，以及选中提示显隐。
// import 顺序同其它 ChatSidebar 测试：kit 先于 ./ChatSidebar（store mock 先生效）。
import { describe, it, expect, vi } from "vitest";
import { render, screen, fireEvent } from "@testing-library/react";
import { makeFetch, setupChatSidebarSuite, session, storeState } from "./chatSidebarTestKit";
import { ChatSidebar } from "./ChatSidebar";

setupChatSidebarSuite();

// 模型上下文（ViewerPage 传入）：modelId + modelKind 齐备才会附带 selection
const MODEL = { modelId: "m_1", modelKind: "ifc" as const, viewer: "xeokit" as const };

function sentBody(spy: ReturnType<typeof makeFetch>) {
  const post = (spy.mock.calls as unknown as [string, RequestInit | undefined][])
    .find(([u, i]) => u.endsWith("/messages") && i?.method === "POST");
  expect(post).toBeTruthy();
  return JSON.parse(post![1]!.body as string);
}

function send(text: string) {
  fireEvent.change(screen.getByPlaceholderText("描述修改需求…"), { target: { value: text } });
  fireEvent.click(screen.getByText("发送"));
}

describe("ChatSidebar 选中上下文", () => {
  it("有选中且有模型 props：请求体附带 selection（字段精确）", () => {
    storeState.selectedId = "0AbC1234";
    const spy = makeFetch();
    vi.stubGlobal("fetch", spy);
    render(<ChatSidebar session={session} {...MODEL} />);
    send("把它改成 6");
    expect(sentBody(spy)).toEqual({
      text: "把它改成 6",
      selection: { modelId: "m_1", kind: "ifc", viewer: "xeokit", entityId: "0AbC1234" },
    });
  });

  it("有选中但没有模型 props：请求体仍只有 text（不带 selection）", () => {
    storeState.selectedId = "0AbC1234";
    const spy = makeFetch();
    vi.stubGlobal("fetch", spy);
    render(<ChatSidebar session={session} />);
    send("hi");
    expect(sentBody(spy)).toEqual({ text: "hi" });
  });

  it("有模型 props 但没有选中：请求体仍只有 text（不带 selection）", () => {
    storeState.selectedId = null;
    const spy = makeFetch();
    vi.stubGlobal("fetch", spy);
    render(<ChatSidebar session={session} {...MODEL} />);
    send("hi");
    expect(sentBody(spy)).toEqual({ text: "hi" });
  });

  it("dxf 模型：selection 带 kind=dxf 与 viewer=dxf", () => {
    storeState.selectedId = "0:line:1";
    const spy = makeFetch();
    vi.stubGlobal("fetch", spy);
    render(<ChatSidebar session={session} modelId="m_1" modelKind="dxf" viewer="dxf" />);
    send("深化");
    expect(sentBody(spy)).toEqual({
      text: "深化",
      selection: { modelId: "m_1", kind: "dxf", viewer: "dxf", entityId: "0:line:1" },
    });
  });

  it("有选中时显示紧凑提示（entityId 截断 + title 全量）", async () => {
    storeState.selectedId = "0ABCDEFGHIJKLMNOPQRSTUV";
    render(<ChatSidebar session={session} {...MODEL} />);
    const hint = await screen.findByTestId("chat-selection-context");
    expect(hint.textContent).toContain("0ABCDEFG…STUV");
    expect(hint.getAttribute("title")).toContain("0ABCDEFGHIJKLMNOPQRSTUV");
  });

  it("没有选中时不显示提示", async () => {
    storeState.selectedId = null;
    render(<ChatSidebar session={session} {...MODEL} />);
    expect(await screen.findByPlaceholderText("描述修改需求…")).toBeTruthy();
    expect(screen.queryByTestId("chat-selection-context")).toBeNull();
  });

  it("选中提示不挤压输入区（提示与输入框各自成行）", async () => {
    storeState.selectedId = "0AbC1234";
    render(<ChatSidebar session={session} {...MODEL} />);
    const hint = await screen.findByTestId("chat-selection-context");
    const input = screen.getByPlaceholderText("描述修改需求…");
    expect(hint.parentElement).not.toBe(input.parentElement);
  });
});
