// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

// chatSelection.ts：把「界面当前选中」折算成对话消息的可选上下文。
// 契约见后端 ChatSelection（server/internal/api/chat_selection.go）：缺省时
// 请求体与既有行为逐字一致（body 只有 text），选中只是附加的界面上下文。
import type { ChatSelection } from "@/api/client";

/** 渲染引擎标识：与后端允许的 viewer 取值一致。 */
export type ChatViewer = "xeokit" | "webifc" | "dxf";

export interface ChatSelectionInput {
  /** viewer store 的当前选中 id（xeokit: GlobalId；webifc: expressID；dxf: 稳定 key）。 */
  selectedId: string | null;
  /** 当前模型 id：缺省表示没有模型上下文，不附带 selection。 */
  modelId?: string;
  /** 当前模型类别（ifc|dxf）。 */
  modelKind?: "ifc" | "dxf";
  /** 当前渲染引擎；缺省时后端按「id 语义不确定」处理。 */
  viewer?: ChatViewer;
}

/**
 * buildChatSelection 计算随消息附带的可选选中上下文。
 * 只有「有选中 + 有模型 id + 有模型类别」三者齐备才返回 selection——
 * 缺一即视为没有可附带上下文（请求体与不带 selection 时完全一致）。
 */
export function buildChatSelection(input: ChatSelectionInput): ChatSelection | undefined {
  const { selectedId, modelId, modelKind, viewer } = input;
  if (!selectedId || !modelId || !modelKind) return undefined;
  return viewer
    ? { modelId, kind: modelKind, viewer, entityId: selectedId }
    : { modelId, kind: modelKind, entityId: selectedId };
}

/** 选中提示里的 entityId 缩略：保留头尾（GlobalId 头 8 位 + 尾 4 位，便于肉眼比对）。 */
export function shortEntityId(id: string, head = 8, tail = 4): string {
  if (id.length <= head + tail + 1) return id;
  return `${id.slice(0, head)}…${id.slice(-tail)}`;
}
