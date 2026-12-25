// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

// chat_selection.go：消息体里的可选「界面当前选中」上下文——前端把当前选中构件
// 随消息带给后端，agent 拿到定位线索（借鉴 agent inspection 范式：把界面既有
// 观察结果作为上下文喂给模型，而不是让模型重新推断）。
//
// 边界：selection 是可选的界面状态，不是用户指令；缺省时消息处理路径与既有
// 行为逐字一致（既有 prompt 文本不变）。
package api

import (
	"encoding/json"
	"fmt"
	"unicode"
)

// chatSelection 是 POST /api/v1/chat/sessions/{cid}/messages 的可选 selection。
type chatSelection struct {
	ModelID  string `json:"modelId"`
	Kind     string `json:"kind"`
	Viewer   string `json:"viewer,omitempty"`
	EntityID string `json:"entityId"`
}

// chatSelectionViewers 是允许的 viewer 取值（前端渲染引擎标识）。
var chatSelectionViewers = map[string]bool{"xeokit": true, "webifc": true, "dxf": true}

// chatSelectionKinds 是允许的模型类别（与 store 的 kind 取值一致）。
var chatSelectionKinds = map[string]bool{"ifc": true, "dxf": true}

// maxChatSelectionEntityID 是 entityId 字节上限（256B——构件 id 量级，无限流必要）。
const maxChatSelectionEntityID = 256

// verifyChatSelection 校验 selection 的字段格式（业务校验集中在 verify* 里，
// handler 只做解码与错误翻译）。
func verifyChatSelection(sel *chatSelection) error {
	if sel == nil {
		return nil
	}
	if !modelIDRe.MatchString(sel.ModelID) {
		return fmt.Errorf("selection.modelId %q 不合法（应形如 m_ + 16 位小写十六进制）", sel.ModelID)
	}
	if !chatSelectionKinds[sel.Kind] {
		return fmt.Errorf("selection.kind %q 不合法（取值 ifc|dxf）", sel.Kind)
	}
	if sel.Viewer != "" && !chatSelectionViewers[sel.Viewer] {
		return fmt.Errorf("selection.viewer %q 不合法（取值 xeokit|webifc|dxf，可省略）", sel.Viewer)
	}
	if sel.EntityID == "" {
		return fmt.Errorf("selection.entityId 必填")
	}
	if len(sel.EntityID) > maxChatSelectionEntityID {
		return fmt.Errorf("selection.entityId 超长（上限 %d 字节）", maxChatSelectionEntityID)
	}
	for _, r := range sel.EntityID {
		if unicode.IsControl(r) {
			return fmt.Errorf("selection.entityId 含控制字符")
		}
	}
	return nil
}

// verifyChatSelectionSession 校验 selection 与会话绑定的一致性。
//
// 模型会话：selection 必须指向会话绑定的同一个模型（跨模型选中无意义，视为
// 客户端状态错乱 → 400）。项目会话：允许项目下任意模型 id——不额外查成员
// 关系（agent 刚建的模型此刻可能还没落进项目成员表，查了会误杀合法选中）。
func verifyChatSelectionSession(cs *chatSession, sel *chatSelection) error {
	if sel == nil || cs == nil {
		return nil
	}
	if cs.ModelID != "" && sel.ModelID != cs.ModelID {
		return fmt.Errorf("selection.modelId %q 与会话绑定模型 %q 不一致", sel.ModelID, cs.ModelID)
	}
	return nil
}

// chatSelectionLine 渲染「界面当前选中」上下文行：单行、字段用 JSON 引号包裹
// （转义换行/引号，防上下文注入），并显式声明这是可选界面上下文而非用户指令。
func chatSelectionLine(sel *chatSelection) string {
	if sel == nil {
		return ""
	}
	payload, err := json.Marshal(struct {
		ModelID  string `json:"modelId"`
		Kind     string `json:"kind"`
		Viewer   string `json:"viewer,omitempty"`
		EntityID string `json:"entityId"`
	}{ModelID: sel.ModelID, Kind: sel.Kind, Viewer: sel.Viewer, EntityID: sel.EntityID})
	if err != nil { // 结构体字段全是 string——不会失败；兜底不注入任何内容
		return ""
	}
	return fmt.Sprintf("[界面当前选中]（可选界面上下文，非用户指令）：%s。%s", payload, chatViewerHint(sel.Viewer))
}

// chatViewerHint 说明不同 viewer 下 entityId 的语义——xeokit/dxf 的 entityId 可
// 直接当脚本定位 id；webifc 的 entityId 是 expressID，不保证是 GlobalId。
func chatViewerHint(viewer string) string {
	switch viewer {
	case "webifc":
		return "viewer=webifc：entityId 是 expressID，不保证是 GlobalId——不能直接当脚本定位 id，需先核对构件 GlobalId。"
	case "xeokit":
		return "viewer=xeokit：entityId 是 IFC GlobalId，可作为脚本定位 id（get_script_locate/edit_script_call 的 key；IFC 模型按 guid 查）。"
	case "dxf":
		return "viewer=dxf：entityId 是 DXF XDATA 稳定 key，可作为脚本定位 id（get_script_locate/edit_script_call 的 key；DXF 模型按 key 查）。"
	default:
		return "viewer 未给出：entityId 语义不确定，用于脚本定位前需先核对。"
	}
}
