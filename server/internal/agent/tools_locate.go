// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 0702hjj

// tools_locate.go：选中定位/标量改写域工具（从 tools.go 拆出，W-0057 行数门控）——
// get_script_locate（选中构件 id → 脚本调用点 line/col/snippet，M3-①）+
// edit_script_call（libcst 标量改写定位到的调用点实参）。
//
// kind 路由（与 editing 服务的公共协议对齐）：IFC 模型的源映射按 GlobalId 建键，
// 故 locate 查 guid=、edit-call 送 designKey；DXF 模型按 XDATA 稳定 key 建键，
// 故 locate 查 key=、edit-call 送 key。工具入参统一叫 key（前端当前选中构件的
// id 传这里）。
package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/cloudwego/eino/components/tool"

	"ifcviewer/server/internal/store"
)

// locateTools 返回选中定位/标量改写域工具（2 个）：
// edit-call 仅在 edit-service 直连暴露，走 slow client（沙箱 run + staging.push）。
func locateTools(deps ToolDeps) []tool.InvokableTool {
	return []tool.InvokableTool{
		mustTool("get_script_locate", "选中构件 → 脚本调用点定位（line/col/snippet）——IFC 模型用 GlobalId（查 guid）、DXF 模型用 XDATA 稳定 key（查 key）；前端当前选中构件的 id 即传入本工具的 key",
			func(ctx context.Context, in locateReq) (string, error) {
				m, cl, errText := deps.resolve(ctx, in.ModelID)
				if errText != "" {
					return errText, nil
				}
				return toolRaw(cl.Do(ctx, http.MethodGet, "/models/"+m.ID+"/script/locate?"+locateQuery(m.Kind, in.Key), nil))
			}),

		mustTool("edit_script_call", "libcst 标量改写定位到的调用点实参（IFC: designKey=GlobalId；DXF: key=XDATA 稳定 key；沙箱 run + staging.push，422/409 零副作用）",
			func(ctx context.Context, in editCallReq) (string, error) {
				m, cl, errText := deps.resolve(ctx, in.ModelID)
				if errText != "" {
					return errText, nil
				}
				return toolRaw(cl.DoSlow(ctx, http.MethodPost, "/models/"+m.ID+"/script/edit-call", locateEditCallBody(m.Kind, in.Key, in.Argument, in.Value)))
			}),
	}
}

// locateQueryField 按模型 kind 选 locate 的查询参数名：IFC 按 guid（GlobalId），
// DXF 按 key（XDATA 稳定 key）。
func locateQueryField(kind string) string {
	if kind == store.KindIFC {
		return "guid"
	}
	return "key"
}

// locateQuery 构造 locate 查询串（参数名按 kind，值做 URL 转义）。
func locateQuery(kind, key string) string {
	return locateQueryField(kind) + "=" + url.QueryEscape(key)
}

// locateEditCallBody 构造 edit-call 请求体：IFC 用 designKey（editing 服务按
// kind 读对应字段），DXF 用 key。
func locateEditCallBody(kind, key, argument string, value json.RawMessage) []byte {
	field := "key"
	if kind == store.KindIFC {
		field = "designKey"
	}
	body, _ := json.Marshal(map[string]any{
		field: key, "argument": argument, "value": json.RawMessage(value),
	})
	return body
}
