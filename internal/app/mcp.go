package app

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"unicode/utf8"
)

type Tool struct {
	Name        string
	Title       string
	Description string
	Group       string
	Scope       string
	Destructive bool
	InputSchema map[string]any
	Handler     func(p Principal, args map[string]any) (any, error)
}

func schemaObj(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func prop(typ, desc string) map[string]any { return map[string]any{"type": typ, "description": desc} }
func propNullable(types []string, desc string) map[string]any {
	return map[string]any{"type": types, "description": desc}
}
func propInt(desc string) map[string]any    { return prop("integer", desc) }
func propString(desc string) map[string]any { return prop("string", desc) }
func propBool(desc string) map[string]any   { return prop("boolean", desc) }

func argString(args map[string]any, key string) (string, bool, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return "", false, nil
	}
	s, ok := v.(string)
	if !ok {
		return "", true, invalidBody(map[string]any{"path": key, "message": "必须是字符串"})
	}
	return s, true, nil
}

func argInt(args map[string]any, key string) (int64, bool, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return 0, false, nil
	}
	switch n := v.(type) {
	case float64:
		if n != float64(int64(n)) {
			return 0, true, invalidBody(map[string]any{"path": key, "message": "必须是整数"})
		}
		return int64(n), true, nil
	case int:
		return int64(n), true, nil
	case int64:
		return n, true, nil
	case json.Number:
		i, err := n.Int64()
		if err != nil {
			return 0, true, invalidBody(map[string]any{"path": key, "message": "必须是整数"})
		}
		return i, true, nil
	default:
		return 0, true, invalidBody(map[string]any{"path": key, "message": "必须是整数"})
	}
}

func argBool(args map[string]any, key string) (bool, bool, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return false, false, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, true, invalidBody(map[string]any{"path": key, "message": "必须是布尔值"})
	}
	return b, true, nil
}

func argStringSlice(args map[string]any, key string) ([]string, bool, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return nil, false, nil
	}
	arr, ok := v.([]any)
	if !ok {
		if ss, ok2 := v.([]string); ok2 {
			return ss, true, nil
		}
		return nil, true, invalidBody(map[string]any{"path": key, "message": "必须是字符串数组"})
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		s, ok := item.(string)
		if !ok {
			return nil, true, invalidBody(map[string]any{"path": key, "message": "必须是字符串数组"})
		}
		out = append(out, s)
	}
	return out, true, nil
}

func argIntSlice(args map[string]any, key string) ([]int64, bool, error) {
	v, ok := args[key]
	if !ok || v == nil {
		return nil, false, nil
	}
	arr, ok := v.([]any)
	if !ok {
		return nil, true, invalidBody(map[string]any{"path": key, "message": "必须是整数数组"})
	}
	out := make([]int64, 0, len(arr))
	for _, item := range arr {
		switch n := item.(type) {
		case float64:
			if n != float64(int64(n)) {
				return nil, true, invalidBody(map[string]any{"path": key, "message": "必须是整数数组"})
			}
			out = append(out, int64(n))
		case json.Number:
			i, err := n.Int64()
			if err != nil {
				return nil, true, invalidBody(map[string]any{"path": key, "message": "必须是整数数组"})
			}
			out = append(out, i)
		default:
			return nil, true, invalidBody(map[string]any{"path": key, "message": "必须是整数数组"})
		}
	}
	return out, true, nil
}

func promptInputFromArgs(args map[string]any, forCreate bool) (PromptInput, error) {
	var in PromptInput
	for key := range args {
		switch key {
		case "title", "user_prompt", "notes":
			s, ok, err := argString(args, key)
			if err != nil {
				return in, err
			}
			if ok {
				switch key {
				case "title":
					in.Title = &s
				case "user_prompt":
					in.UserPrompt = &s
				case "notes":
					in.Notes = &s
				}
			}
		case "folder_id":
			in.FolderIDSet = true
			if args[key] == nil {
				in.FolderID = nil
			} else {
				id, _, err := argInt(args, key)
				if err != nil || id < 1 {
					return in, invalidBody(map[string]any{"path": "folder_id", "message": "必须是 >= 1 的整数或 null"})
				}
				in.FolderID = &id
			}
		case "tags":
			tags, ok, err := argStringSlice(args, key)
			if err != nil {
				return in, err
			}
			if ok {
				in.TagsSet = true
				in.Tags = tags
			}
		case "favorite":
			b, ok, err := argBool(args, key)
			if err != nil {
				return in, err
			}
			if ok {
				in.Favorite = &b
			}
		case "remember_variables":
			b, ok, err := argBool(args, key)
			if err != nil {
				return in, err
			}
			if ok {
				in.RememberVariables = &b
			}
		case "change_note":
			s, ok, err := argString(args, key)
			if err != nil {
				return in, err
			}
			if ok {
				if utf8.RuneCountInString(s) > 30 {
					return in, invalidBody(map[string]any{"path": "change_note", "message": "版本备注不能超过 30 字"})
				}
				in.ChangeNote = &s
			}
		case "id":
			if forCreate {
				return in, invalidBody(map[string]any{"path": "id", "message": "创建时不允许传 id"})
			}
		default:
			return in, invalidBody(map[string]any{"path": key, "message": "不支持的参数"})
		}
	}
	return in, nil
}

func (a *App) tools() []Tool {
	return []Tool{
		{
			Name: "prompt_search", Title: "检索提示词", Group: "提示词", Scope: "read",
			Description: "按关键词、文件夹、标签、收藏筛选提示词，返回 id、标题、标签与更新时间（不含正文）。",
			InputSchema: schemaObj(map[string]any{
				"q":         propString("关键词（中文可用；为空表示不过滤）"),
				"folder_id": propNullable([]string{"integer", "null"}, "文件夹 id（包含全部后代文件夹）；null 表示不限"),
				"tag":       propNullable([]string{"string", "null"}, "标签名；null 表示不限"),
				"favorite":  propNullable([]string{"boolean", "null"}, "仅看收藏"),
				"sort":      map[string]any{"type": "string", "enum": []string{"updated", "custom"}, "description": "排序方式（updated=最近更新，custom=自定义顺序）"},
				"limit":     propInt("返回条数（1-200，默认 20）"),
				"offset":    propInt("偏移量，默认 0"),
			}),
			Handler: func(p Principal, args map[string]any) (any, error) {
				q, _, _ := argString(args, "q")
				tag, tagSet, err := argString(args, "tag")
				if err != nil {
					return nil, err
				}
				var tagPtr *string
				if tagSet {
					tagPtr = &tag
				}
				fav, favSet, err := argBool(args, "favorite")
				if err != nil {
					return nil, err
				}
				var favPtr *bool
				if favSet {
					favPtr = &fav
				}
				var folderPtr *int64
				if args["folder_id"] != nil {
					id, _, err := argInt(args, "folder_id")
					if err != nil {
						return nil, err
					}
					folderPtr = &id
				}
				sortBy, _, _ := argString(args, "sort")
				if sortBy == "" {
					sortBy = "updated"
				}
				limit64, _, err := argInt(args, "limit")
				if err != nil {
					return nil, err
				}
				offset64, _, err := argInt(args, "offset")
				if err != nil {
					return nil, err
				}
				limit := int(limit64)
				if limit <= 0 {
					limit = 20
				}
				if limit > 200 {
					limit = 200
				}
				offset := int(offset64)
				if offset < 0 {
					offset = 0
				}
				result, err := a.listPrompts(ListParams{Q: q, FolderID: folderPtr, Tag: tagPtr, Favorite: favPtr, Sort: sortBy, Limit: limit, Offset: offset})
				if err != nil {
					return nil, err
				}
				items := make([]map[string]any, 0, len(result.Items))
				for _, p := range result.Items {
					items = append(items, map[string]any{
						"id": p.ID, "title": p.Title, "folder_id": p.FolderID, "tags": p.Tags,
						"favorite": p.Favorite, "updated_at": p.UpdatedAt, "version_no": p.VersionNo,
					})
				}
				return map[string]any{"total": result.Total, "limit": result.Limit, "offset": result.Offset, "items": items}, nil
			},
		},
		{
			Name: "prompt_get", Title: "获取提示词详情", Group: "提示词", Scope: "read",
			Description: "按 id 取提示词完整内容（用户提示词、备注、标签）。同时返回 variables（变量名列表）与 defaults（变量默认值表：变量名→字面默认值，来自 {{变量名 | default(默认值)}}；没有默认值的变量不在表中）。变量名只允许 1–64 位 Unicode 字母、数字、下划线(_)或连字符(-)，不能包含空格、点号、斜杠、括号等其它字符；像 {{目标 技能}} 这样带空格的写法不是合法变量，不会出现在 variables/defaults 中（正文里仍按字面保留）。",
			InputSchema: schemaObj(map[string]any{"id": propInt("prompt id")}, "id"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				prompt, err := a.getPrompt(id)
				if err != nil {
					return nil, err
				}
				if prompt == nil {
					return nil, notFound()
				}
				scan := scanVariables(prompt.UserPrompt)
				return map[string]any{"prompt": prompt, "variables": scan.Variables, "defaults": scan.Defaults}, nil
			},
		},
		{
			Name: "prompt_render", Title: "渲染提示词", Group: "提示词", Scope: "read",
			Description: "用给定变量值渲染 user_prompt（唯一复制执行内容）。变量支持 {{变量名}} 与 {{变量名 | default(默认值)}}：变量名只允许 1–64 位 Unicode 字母、数字、下划线(_)或连字符(-)，不能包含空格、点号、斜杠、括号等其它字符（多词用下划线，如 {{目标_技能}}、{{user_name}}；含空格或非法字符的 {{...}} 不会被识别为变量，按字面输出）。只支持 default 过滤器，竖线可转义为 \\|，default() 是空串；默认值为字面文本，两端成对引号会剥掉并保留引号内空白，同时把字面 \\n 转为真实换行；不认识的过滤器写法按字面输出。显式提供的字符串值（包括空串）优先；未提供或非字符串时有默认值则用默认值，否则原样保留并列入 missing。",
			InputSchema: schemaObj(map[string]any{
				"id":     propInt("prompt id"),
				"values": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": "变量名到字符串值的映射；省略或非字符串的变量若有 default(默认值) 则用默认值，显式空串算已提供"},
			}, "id"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				prompt, err := a.getPrompt(id)
				if err != nil {
					return nil, err
				}
				if prompt == nil {
					return nil, notFound()
				}
				values := map[string]any{}
				if raw, ok := args["values"].(map[string]any); ok {
					values = raw
				}
				scan := scanVariables(prompt.UserPrompt)
				user, missing := renderVariables(prompt.UserPrompt, values, scan.Defaults)
				return map[string]any{"user_prompt": user, "missing": missing}, nil
			},
		},
		{
			Name: "prompt_versions", Title: "列出版本历史", Group: "提示词", Scope: "read",
			Description: "列出一个提示词的版本摘要（version_no / created_at / title），升序。",
			InputSchema: schemaObj(map[string]any{"id": propInt("prompt id")}, "id"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				items, err := a.listVersions(id)
				if err != nil {
					return nil, err
				}
				return map[string]any{"items": items}, nil
			},
		},
		{
			Name: "prompt_version_diff", Title: "版本差异", Group: "提示词", Scope: "read",
			Description: "对比提示词两个版本的 unified diff（如 from=1,to=2）。",
			InputSchema: schemaObj(map[string]any{
				"id": propInt("prompt id"), "from": propInt("起始版本号"), "to": propInt("目标版本号"),
			}, "id", "from", "to"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				from, _, err := argInt(args, "from")
				if err != nil || from < 1 {
					return nil, invalidBody(map[string]any{"path": "from", "message": "必须提供正整数版本号"})
				}
				to, _, err := argInt(args, "to")
				if err != nil || to < 1 {
					return nil, invalidBody(map[string]any{"path": "to", "message": "必须提供正整数版本号"})
				}
				diff, err := a.diffVersions(id, int(from), int(to))
				if err != nil {
					return nil, err
				}
				return map[string]any{"diff": diff}, nil
			},
		},
		{
			Name: "prompt_create", Title: "新建提示词", Group: "提示词", Scope: "write",
			Description: "新建提示词，自动生成首版。user_prompt 是唯一会被复制给 agent 执行的完整提示词，必须自包含（角色、任务、约束、输出格式、变量占位都在其中）；变量占位支持 {{变量名}} 与 {{变量名 | default(默认值)}}（只支持 default 过滤器；用户未要求默认值时不要擅自添加）。变量名只允许 1–64 位 Unicode 字母、数字、下划线(_)或连字符(-)，不能包含空格、点号、斜杠、括号或其它标点；多个词用下划线连接（如 {{目标_技能}}、{{数据库类型}}、{{user_name}}），禁止写 {{目标 技能}} 这类带空格的变量，否则平台不会识别该变量；change_note 用一句话说明本版用途（不超过 30 字）。",
			InputSchema: schemaObj(map[string]any{
				"title":              propString("标题"),
				"user_prompt":        propString("核心内容：完整、自包含、会被复制给 agent 执行的提示词（含角色/任务/约束/输出格式/变量占位；变量可写 {{变量名}} 或 {{变量名 | default(默认值)}}；变量名仅允许 1–64 位 Unicode 字母/数字/下划线/连字符，不能含空格，多词用下划线如 {{目标_技能}}）"),
				"notes":              propString("备注/使用说明"),
				"change_note":        propString("版本修改备注：简短说明本次创建/修改主要做了什么（不超过 30 字，随版本保存）"),
				"folder_id":          propNullable([]string{"integer", "null"}, "文件夹 id 或 null"),
				"tags":               map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"favorite":           propBool("是否收藏"),
				"remember_variables": propBool("是否记住变量值（默认 true；变量值仅存浏览器本地）"),
			}),
			Handler: func(p Principal, args map[string]any) (any, error) {
				in, err := promptInputFromArgs(args, true)
				if err != nil {
					return nil, err
				}
				return a.createPrompt(in)
			},
		},
		{
			Name: "prompt_update", Title: "更新提示词", Group: "提示词", Scope: "write",
			Description: "按字段更新提示词（只提交需要改的字段），只有内容字段（title / user_prompt / notes）真的变化时才生成新版本。user_prompt 是唯一复制给 agent 执行的完整提示词，修改后仍须自包含；必须保留原有合法变量与 {{变量名 | default(默认值)}} 默认值语法：变量名只允许 1–64 位 Unicode 字母、数字、下划线(_)或连字符(-)，不能包含空格、点号、斜杠、括号等其它字符；如发现 {{目标 技能}} 这类含空格/非法字符的占位符，应改为下划线连接的合法变量名并同步更新正文引用（除非用户明确要求修改/移除，不要改成其它过滤器或展开默认值）；change_note 用一句简短的话说明本次改了什么（不超过 30 字，随版本保存）。",
			InputSchema: schemaObj(map[string]any{
				"id": propInt("prompt id"), "title": propString("标题"),
				"user_prompt":        propString("核心内容：完整、自包含、会被复制给 agent 执行的提示词；保留原有合法 {{变量名}} / {{变量名 | default(默认值)}} 写法；变量名仅允许 1–64 位 Unicode 字母/数字/下划线/连字符，不能含空格，多词用下划线如 {{目标_技能}}"),
				"notes":              propString("备注/使用说明"),
				"change_note":        propString("版本修改备注：简短说明本次创建/修改主要做了什么（不超过 30 字，随版本保存）"),
				"folder_id":          propNullable([]string{"integer", "null"}, "文件夹 id 或 null"),
				"tags":               map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
				"favorite":           propBool("是否收藏"),
				"remember_variables": propBool("是否记住变量值（仅改此开关不会产生新版本）"),
			}, "id"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				in, err := promptInputFromArgs(args, false)
				if err != nil {
					return nil, err
				}
				return a.updatePrompt(id, in)
			},
		},
		{
			Name: "prompt_delete", Title: "删除提示词", Group: "提示词", Scope: "write", Destructive: true,
			Description: "删除一个提示词及其版本历史、标签关联（不可恢复）。",
			InputSchema: schemaObj(map[string]any{"id": propInt("prompt id")}, "id"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				if err := a.deletePrompt(id); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": id}, nil
			},
		},
		{
			Name: "prompt_bulk", Title: "批量操作提示词", Group: "提示词", Scope: "write", Destructive: true,
			Description: "批量收藏、移动或删除提示词；action=delete 时不可恢复。",
			InputSchema: schemaObj(map[string]any{
				"action":    map[string]any{"type": "string", "enum": []string{"favorite", "move", "delete"}},
				"ids":       map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
				"folder_id": propNullable([]string{"integer", "null"}, "仅 move 使用：目标文件夹 id 或 null"),
			}, "action", "ids"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				action, _, err := argString(args, "action")
				if err != nil {
					return nil, err
				}
				ids, _, err := argIntSlice(args, "ids")
				if err != nil {
					return nil, err
				}
				_, folderSet := args["folder_id"]
				var folderID *int64
				if folderSet && args["folder_id"] != nil {
					id, _, err := argInt(args, "folder_id")
					if err != nil {
						return nil, err
					}
					folderID = &id
				}
				return a.bulkPrompts(action, ids, folderSet, folderID)
			},
		},
		{
			Name: "prompt_reorder", Title: "调整提示词顺序", Group: "提示词", Scope: "write",
			Description: "按给定 id 顺序保存提示词的自定义排序。",
			InputSchema: schemaObj(map[string]any{
				"ids": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
			}, "ids"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				ids, _, err := argIntSlice(args, "ids")
				if err != nil {
					return nil, err
				}
				if err := a.reorderPrompts(ids); err != nil {
					return nil, err
				}
				return map[string]any{"ok": true}, nil
			},
		},
		{
			Name: "prompt_version_rollback", Title: "回滚提示词版本", Group: "提示词", Scope: "write", Destructive: true,
			Description: "将提示词内容回滚到指定版本，并生成一个新版本记录。",
			InputSchema: schemaObj(map[string]any{"id": propInt("prompt id"), "version_no": propInt("目标版本号")}, "id", "version_no"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				v, _, err := argInt(args, "version_no")
				if err != nil || v < 1 {
					return nil, invalidBody(map[string]any{"path": "version_no", "message": "必须提供正整数版本号"})
				}
				return a.rollbackToVersion(id, int(v))
			},
		},
		{
			Name: "folder_list", Title: "列出文件夹", Group: "文件夹", Scope: "read",
			Description: "列出全部文件夹（含 parent_id 与 sort_order）。",
			InputSchema: schemaObj(map[string]any{}),
			Handler: func(p Principal, args map[string]any) (any, error) {
				items, err := a.listFolders()
				if err != nil {
					return nil, err
				}
				return map[string]any{"items": items}, nil
			},
		},
		{
			Name: "folder_create", Title: "新建文件夹", Group: "文件夹", Scope: "write",
			Description: "新建文件夹，可指定父文件夹 id。",
			InputSchema: schemaObj(map[string]any{
				"name":       propString("文件夹名称"),
				"parent_id":  propNullable([]string{"integer", "null"}, "父文件夹 id 或 null"),
				"sort_order": propInt("排序位"),
			}, "name"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				name, _, _ := argString(args, "name")
				in := FolderInput{NameSet: true, Name: name}
				if args["parent_id"] != nil {
					id, _, err := argInt(args, "parent_id")
					if err != nil {
						return nil, err
					}
					in.ParentIDSet = true
					in.ParentID = &id
				}
				if n, ok, err := argInt(args, "sort_order"); err != nil {
					return nil, err
				} else if ok {
					in.SortOrderSet = true
					in.SortOrder = int(n)
				}
				return a.createFolder(in)
			},
		},
		{
			Name: "folder_update", Title: "更新文件夹", Group: "文件夹", Scope: "write",
			Description: "重命名文件夹、调整父文件夹或排序位。",
			InputSchema: schemaObj(map[string]any{
				"id": propInt("文件夹 id"), "name": propString("新名称"),
				"parent_id":  propNullable([]string{"integer", "null"}, "新父文件夹 id 或 null"),
				"sort_order": propInt("排序位"),
			}, "id"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				var in FolderInput
				if name, ok, err := argString(args, "name"); err != nil {
					return nil, err
				} else if ok {
					in.NameSet = true
					in.Name = name
				}
				if _, ok := args["parent_id"]; ok {
					in.ParentIDSet = true
					if args["parent_id"] != nil {
						pid, _, err := argInt(args, "parent_id")
						if err != nil {
							return nil, err
						}
						in.ParentID = &pid
					}
				}
				if n, ok, err := argInt(args, "sort_order"); err != nil {
					return nil, err
				} else if ok {
					in.SortOrderSet = true
					in.SortOrder = int(n)
				}
				return a.updateFolder(id, in)
			},
		},
		{
			Name: "folder_delete", Title: "删除文件夹", Group: "文件夹", Scope: "write", Destructive: true,
			Description: "删除空文件夹；有子文件夹或仍有提示词时会被拒绝。",
			InputSchema: schemaObj(map[string]any{"id": propInt("文件夹 id")}, "id"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				if err := a.deleteFolder(id); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": id}, nil
			},
		},
		{
			Name: "folder_reorder", Title: "调整文件夹顺序", Group: "文件夹", Scope: "write",
			Description: "对同一父级下的文件夹重新排序。",
			InputSchema: schemaObj(map[string]any{
				"parent_id": propNullable([]string{"integer", "null"}, "父文件夹 id 或 null"),
				"ids":       map[string]any{"type": "array", "items": map[string]any{"type": "integer"}},
			}, "parent_id", "ids"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				var parentID *int64
				if args["parent_id"] != nil {
					id, _, err := argInt(args, "parent_id")
					if err != nil {
						return nil, err
					}
					parentID = &id
				}
				ids, _, err := argIntSlice(args, "ids")
				if err != nil {
					return nil, err
				}
				if err := a.reorderFolders(parentID, ids); err != nil {
					return nil, err
				}
				return map[string]any{"ok": true}, nil
			},
		},
		{
			Name: "tag_list", Title: "列出标签", Group: "标签", Scope: "read",
			Description: "列出全部标签及各自关联的提示词数量。",
			InputSchema: schemaObj(map[string]any{}),
			Handler: func(p Principal, args map[string]any) (any, error) {
				items, err := a.listTags()
				if err != nil {
					return nil, err
				}
				return map[string]any{"items": items}, nil
			},
		},
		{
			Name: "tag_create", Title: "新建标签", Group: "标签", Scope: "write",
			Description: "创建一个新标签。",
			InputSchema: schemaObj(map[string]any{"name": propString("标签名称")}, "name"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				name, _, _ := argString(args, "name")
				return a.createTag(name)
			},
		},
		{
			Name: "tag_rename", Title: "重命名标签", Group: "标签", Scope: "write",
			Description: "重命名标签；若目标名称已存在则合并两个标签。",
			InputSchema: schemaObj(map[string]any{"id": propInt("标签 id"), "name": propString("新名称")}, "id", "name"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				name, _, _ := argString(args, "name")
				return a.renameTag(id, name)
			},
		},
		{
			Name: "tag_delete", Title: "删除标签", Group: "标签", Scope: "write", Destructive: true,
			Description: "删除标签并移除它与提示词的关联。",
			InputSchema: schemaObj(map[string]any{"id": propInt("标签 id")}, "id"),
			Handler: func(p Principal, args map[string]any) (any, error) {
				id, _, err := argInt(args, "id")
				if err != nil || id < 1 {
					return nil, invalidBody(map[string]any{"path": "id", "message": "必须提供正整数 id"})
				}
				if err := a.deleteTag(id); err != nil {
					return nil, err
				}
				return map[string]any{"deleted": id}, nil
			},
		},
	}
}

func (a *App) findTool(name string) *Tool {
	for _, t := range a.tools() {
		if t.Name == name {
			return &t
		}
	}
	return nil
}

func (a *App) callTool(p Principal, name string, args map[string]any) (any, error) {
	tool := a.findTool(name)
	if tool == nil {
		return nil, apiErr(404, "tool_not_found", "未知的 MCP 工具："+name)
	}
	if tool.Scope == "write" && p.Kind == "token" && p.Scope != "write" {
		return nil, &AppError{Status: 403, Code: "insufficient_scope", Message: "该令牌是只读（read），不能调用写操作工具；请使用读写（write）令牌。"}
	}
	if args == nil {
		args = map[string]any{}
	}
	return tool.Handler(p, args)
}

func (a *App) mcpToolDefinition(t Tool) map[string]any {
	return map[string]any{
		"name":        t.Name,
		"title":       t.Title,
		"description": t.Description,
		"inputSchema": t.InputSchema,
		"annotations": map[string]any{
			"readOnlyHint":    t.Scope == "read",
			"destructiveHint": t.Destructive,
		},
	}
}

// handleMCPHTTP implements stateless Streamable HTTP MCP at POST /mcp (Bearer-only).
func (a *App) handleMCPHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_, _ = w.Write([]byte(`{"error":"method_not_allowed","message":"MCP 端点是**无状态**的：用 POST /mcp 发送 JSON-RPC（不要建立会话）。"}`))
		return
	}
	authHeader := r.Header.Get("Authorization")
	plain := bearerPlaintext(authHeader)
	if plain == "" {
		writeJSONStatus(w, 401, map[string]any{"error": "unauthorized"})
		return
	}
	tokenID, _, scope, ok := a.resolveAPIToken(plain)
	if !ok {
		writeJSONStatus(w, 401, map[string]any{"error": "unauthorized"})
		return
	}
	principal := Principal{Kind: "token", Username: "admin", Channel: "mcp", TokenID: &tokenID, Scope: scope}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	if err != nil {
		writeJSONStatus(w, 400, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "无法读取请求体"}})
		return
	}
	var req struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      json.RawMessage `json:"id"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		writeJSONStatus(w, 200, map[string]any{"jsonrpc": "2.0", "id": nil, "error": map[string]any{"code": -32700, "message": "请求不是合法 JSON"}})
		return
	}
	if strings.HasPrefix(req.Method, "notifications/") || len(req.ID) == 0 || string(req.ID) == "null" {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	reply := func(result any) {
		writeJSONStatus(w, 200, map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "result": result})
	}
	fail := func(code int, message string) {
		writeJSONStatus(w, 200, map[string]any{"jsonrpc": "2.0", "id": json.RawMessage(req.ID), "error": map[string]any{"code": code, "message": message}})
	}
	switch req.Method {
	case "initialize":
		protocolVersion := "2025-03-26"
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(req.Params) > 0 && json.Unmarshal(req.Params, &params) == nil && params.ProtocolVersion != "" {
			protocolVersion = params.ProtocolVersion
		}
		reply(map[string]any{
			"protocolVersion": protocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{"listChanged": false}},
			"serverInfo":      map[string]any{"name": "promptmanager", "version": a.cfg.Version},
		})
	case "ping":
		reply(map[string]any{})
	case "tools/list":
		tools := a.tools()
		defs := make([]map[string]any, 0, len(tools))
		for _, t := range tools {
			defs = append(defs, a.mcpToolDefinition(t))
		}
		reply(map[string]any{"tools": defs})
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			fail(-32602, "params 格式不正确")
			return
		}
		result, err := a.callTool(principal, params.Name, params.Arguments)
		if err != nil {
			appErr := asAppError(err)
			text := err.Error()
			if appErr != nil {
				text = appErr.Code
				if appErr.Message != "" {
					text = appErr.Code + ": " + appErr.Message
				}
			}
			reply(map[string]any{"content": []map[string]any{{"type": "text", "text": text}}, "isError": true})
			return
		}
		if s, ok := result.(string); ok {
			reply(map[string]any{"content": []map[string]any{{"type": "text", "text": s}}})
			return
		}
		pretty, _ := json.MarshalIndent(result, "", "  ")
		reply(map[string]any{"content": []map[string]any{{"type": "text", "text": string(pretty)}}})
	default:
		fail(-32601, "Method not found: "+req.Method)
	}
}

func bearerPlaintext(header string) string {
	if header == "" {
		return ""
	}
	parts := strings.Fields(header)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return strings.TrimSpace(parts[1])
}

func writeJSONStatus(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// runMCPStdio bridges newline-delimited JSON-RPC on stdio to this server's /mcp endpoint.
// stdout is reserved for JSON-RPC; diagnostics go to stderr.
func runMCPStdio() error {
	base := strings.TrimRight(strings.TrimSpace(os.Getenv("PM_API_URL")), "/")
	if base == "" {
		port := strings.TrimSpace(os.Getenv("PORT"))
		if port == "" {
			port = "8767"
		}
		base = "http://127.0.0.1:" + port
	}
	token := strings.TrimSpace(os.Getenv("PM_API_TOKEN"))
	fmt.Fprintf(os.Stderr, "promptmanager MCP server (stdio) — API=%s｜token=%s\n", base, map[bool]string{true: "已设置", false: "未设置（工具调用会返回明确错误）"}[token != ""])
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 1024*1024), 8*1024*1024)
	client := &http.Client{}
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		req, err := http.NewRequest(http.MethodPost, base+"/mcp", bytes.NewReader(line))
		if err != nil {
			fmt.Fprintf(os.Stderr, "MCP 请求构造失败: %v\n", err)
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("X-PM-Channel", "mcp")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			fmt.Fprintf(os.Stderr, "MCP HTTP 调用失败: %v\n", err)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if len(body) > 0 {
			// echo the JSON-RPC response (one line per response)
			trimmed := strings.TrimSpace(string(body))
			fmt.Fprintln(os.Stdout, trimmed)
		}
	}
	return scanner.Err()
}
