// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

// chat_selection_test.go：消息体可选 selection（「界面当前选中」上下文）契约测试——
// 校验层（400）、模型会话一致性（400）、prompt 注入与缺省不变。
package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ifcviewer/server/internal/store"
)

// postChatMessage 向会话发一条消息，返回 recorder（调用方断言状态码与 prompt）。
func postChatMessage(t *testing.T, h *ChatHandler, cs *chatSession, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/chat/sessions/"+cs.ID+"/messages", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.mux.ServeHTTP(rec, req)
	return rec
}

// TestPostMessageSelectionInjected 模型会话带 selection：prompt 含选中上下文
// （modelId/kind/viewer/entityId）+ [用户需求]，并声明是可选界面上下文。
func TestPostMessageSelectionInjected(t *testing.T) {
	spy := &spyModel{}
	h := newSpyChatHandler(t, spy, "")
	cs, err := doChatCreate(h, `{"title":"t","modelId":"m_aaaaaaaaaaaaaaaa"}`)
	if err != nil {
		t.Fatal(err)
	}
	rec := postChatMessage(t, h, cs, `{"text":"把它改成 6","selection":{
		"modelId":"m_aaaaaaaaaaaaaaaa","kind":"ifc","viewer":"xeokit","entityId":"0AbC123"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	got := capturedPrompt(t, spy)
	for _, want := range []string{
		"[界面当前选中]", "m_aaaaaaaaaaaaaaaa", `"kind":"ifc"`, `"viewer":"xeokit"`,
		`"entityId":"0AbC123"`, "[用户需求] 把它改成 6",
		"可选界面上下文", "非用户指令", "GlobalId", "脚本定位 id",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("prompt 缺少 %q:\n%s", want, got)
		}
	}
}

// TestPostMessageSelectionWebifcHint webifc viewer：entityId 是 expressID，
// 明确不保证是 GlobalId（不能直接当脚本定位 id）。
func TestPostMessageSelectionWebifcHint(t *testing.T) {
	spy := &spyModel{}
	h := newSpyChatHandler(t, spy, "")
	cs, err := doChatCreate(h, `{"title":"t","modelId":"m_aaaaaaaaaaaaaaaa"}`)
	if err != nil {
		t.Fatal(err)
	}
	rec := postChatMessage(t, h, cs, `{"text":"hi","selection":{
		"modelId":"m_aaaaaaaaaaaaaaaa","kind":"ifc","viewer":"webifc","entityId":"42"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	got := capturedPrompt(t, spy)
	if !strings.Contains(got, "expressID") || !strings.Contains(got, "不保证是 GlobalId") {
		t.Errorf("webifc 应说明 entityId 是 expressID:\n%s", got)
	}
}

// TestPostMessageSelectionOmittedViewer viewer 可省略：仍注入选中上下文，
// 并说明语义待核对（不臆断 viewer 语义）。
func TestPostMessageSelectionOmittedViewer(t *testing.T) {
	spy := &spyModel{}
	h := newSpyChatHandler(t, spy, "")
	cs, err := doChatCreate(h, `{"title":"t","modelId":"m_aaaaaaaaaaaaaaaa"}`)
	if err != nil {
		t.Fatal(err)
	}
	rec := postChatMessage(t, h, cs, `{"text":"hi","selection":{
		"modelId":"m_aaaaaaaaaaaaaaaa","kind":"dxf","entityId":"0:line:1"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	got := capturedPrompt(t, spy)
	if !strings.Contains(got, `"entityId":"0:line:1"`) || !strings.Contains(got, `"kind":"dxf"`) {
		t.Errorf("省略 viewer 时仍应注入选中上下文:\n%s", got)
	}
	if strings.Contains(got, `"viewer"`) {
		t.Errorf("viewer 省略时不应出现该字段:\n%s", got)
	}
}

// TestPostMessageWithoutSelectionKeepsPrompt 无 selection：既有 prompt 文本不变
// （不出现选中上下文段）。
func TestPostMessageWithoutSelectionKeepsPrompt(t *testing.T) {
	spy := &spyModel{}
	h := newSpyChatHandler(t, spy, "")
	cs, err := doChatCreate(h, `{"title":"t","modelId":"m_aaaaaaaaaaaaaaaa"}`)
	if err != nil {
		t.Fatal(err)
	}
	rec := postChatMessage(t, h, cs, `{"text":"hi"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	got := capturedPrompt(t, spy)
	if strings.Contains(got, "[界面当前选中]") {
		t.Errorf("无 selection 不应注入选中上下文:\n%s", got)
	}
	if !strings.Contains(got, "data/uploads/m_aaaaaaaaaaaaaaaa.ifc") || !strings.Contains(got, "[用户需求] hi") {
		t.Errorf("应保留既有系统上下文格式:\n%s", got)
	}
}

// TestPostMessageInvalidSelection400 非法 selection → 400（verify 层拦截，
// 消息不下发）。
func TestPostMessageInvalidSelection400(t *testing.T) {
	cases := map[string]string{
		"modelId 格式":  `{"modelId":"model_1","kind":"ifc","entityId":"x"}`,
		"modelId 缺失":  `{"kind":"ifc","entityId":"x"}`,
		"kind 非法":     `{"modelId":"m_aaaaaaaaaaaaaaaa","kind":"ifc2","entityId":"x"}`,
		"kind 缺失":     `{"modelId":"m_aaaaaaaaaaaaaaaa","entityId":"x"}`,
		"viewer 非法":   `{"modelId":"m_aaaaaaaaaaaaaaaa","kind":"ifc","viewer":"blender","entityId":"x"}`,
		"entityId 缺失": `{"modelId":"m_aaaaaaaaaaaaaaaa","kind":"ifc"}`,
		"entityId 超长": `{"modelId":"m_aaaaaaaaaaaaaaaa","kind":"ifc","entityId":"` + strings.Repeat("a", 257) + `"}`,
		"entityId 换行": `{"modelId":"m_aaaaaaaaaaaaaaaa","kind":"ifc","entityId":"a\nb"}`,
	}
	for name, sel := range cases {
		t.Run(name, func(t *testing.T) {
			spy := &spyModel{}
			h := newSpyChatHandler(t, spy, "")
			cs, err := doChatCreate(h, `{"title":"t","modelId":"m_aaaaaaaaaaaaaaaa"}`)
			if err != nil {
				t.Fatal(err)
			}
			rec := postChatMessage(t, h, cs, `{"text":"hi","selection":`+sel+`}`)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body = %s, want 400", rec.Code, rec.Body)
			}
			if spy.captured() != "" {
				t.Errorf("非法 selection 不应下发消息: %s", spy.captured())
			}
		})
	}
}

// TestPostMessageSelectionModelMismatch400 模型会话：selection.modelId 与
// 会话绑定模型不一致 → 400。
func TestPostMessageSelectionModelMismatch400(t *testing.T) {
	spy := &spyModel{}
	h := newSpyChatHandler(t, spy, "")
	cs, err := doChatCreate(h, `{"title":"t","modelId":"m_aaaaaaaaaaaaaaaa"}`)
	if err != nil {
		t.Fatal(err)
	}
	rec := postChatMessage(t, h, cs, `{"text":"hi","selection":{
		"modelId":"m_bbbbbbbbbbbbbbbb","kind":"ifc","viewer":"xeokit","entityId":"x"}}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d body = %s, want 400", rec.Code, rec.Body)
	}
	if spy.captured() != "" {
		t.Errorf("模型不匹配不应下发消息: %s", spy.captured())
	}
}

// TestPostMessageProjectSessionSelection 项目会话：带 selection 也能注入
// （项目下模型 id 允许任意合法 id，不查成员关系）。
func TestPostMessageProjectSessionSelection(t *testing.T) {
	spy := &spyModel{}
	h := newSpyChatHandler(t, spy, "")
	dataDir := h.deps.DataDir
	ps := store.NewProjectStore(dataDir)
	h.deps.Ps = ps
	h.deps.St = store.NewStore(dataDir)
	p, err := ps.CreateWithKind("ifc 项目", "ifc")
	if err != nil {
		t.Fatal(err)
	}
	skel, err := h.deps.St.CreateWithKindInProject("骨架", 0, strings.NewReader(""), store.KindIFC, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := ps.AddModel(p.ID, skel.ID, store.KindIFC, "骨架", "ready"); err != nil {
		t.Fatal(err)
	}
	cs, err := doChatCreate(h, `{"title":"t","projectId":"`+p.ID+`"}`)
	if err != nil {
		t.Fatal(err)
	}
	rec := postChatMessage(t, h, cs, `{"text":"深化它","selection":{
		"modelId":"m_cccccccccccccccc","kind":"ifc","viewer":"xeokit","entityId":"0AbC"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body)
	}
	got := capturedPrompt(t, spy)
	for _, want := range []string{"[界面当前选中]", "m_cccccccccccccccc", `"entityId":"0AbC"`, "[用户需求] 深化它"} {
		if !strings.Contains(got, want) {
			t.Errorf("项目会话 prompt 缺少 %q:\n%s", want, got)
		}
	}
}

// TestVerifyChatSelection 单测：verify 层规则（viewer 可选、entityId 边界）。
func TestVerifyChatSelection(t *testing.T) {
	ok := &chatSelection{ModelID: "m_aaaaaaaaaaaaaaaa", Kind: "ifc", Viewer: "xeokit", EntityID: "0AbC"}
	if err := verifyChatSelection(ok); err != nil {
		t.Fatalf("合法 selection 应通过: %v", err)
	}
	if err := verifyChatSelection(nil); err != nil {
		t.Fatalf("nil selection 应通过: %v", err)
	}
	// entityId 边界：256B 通过、257B 拒绝。
	edge := &chatSelection{ModelID: "m_aaaaaaaaaaaaaaaa", Kind: "dxf", EntityID: strings.Repeat("a", 256)}
	if err := verifyChatSelection(edge); err != nil {
		t.Fatalf("256 字节 entityId 应通过: %v", err)
	}
	edge.EntityID = strings.Repeat("a", 257)
	if err := verifyChatSelection(edge); err == nil {
		t.Fatal("257 字节 entityId 应拒绝")
	}
	// 会话一致性：模型会话要求同一模型。
	cs := &chatSession{ModelID: "m_aaaaaaaaaaaaaaaa"}
	if err := verifyChatSelectionSession(cs, ok); err != nil {
		t.Fatalf("同模型 selection 应通过: %v", err)
	}
	other := &chatSelection{ModelID: "m_bbbbbbbbbbbbbbbb", Kind: "ifc", EntityID: "x"}
	if err := verifyChatSelectionSession(cs, other); err == nil {
		t.Fatal("模型不一致应拒绝")
	}
	// 项目会话：任意合法模型 id 都放行（不查成员关系）。
	pc := &chatSession{ProjectID: "p_0000000000000001"}
	if err := verifyChatSelectionSession(pc, other); err != nil {
		t.Fatalf("项目会话应放行: %v", err)
	}
}
