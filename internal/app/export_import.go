package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode/utf8"
)

type ExportVersion struct {
	VersionNo  int    `json:"version_no"`
	Title      string `json:"title"`
	UserPrompt string `json:"user_prompt"`
	Notes      string `json:"notes"`
	ChangeNote string `json:"change_note"`
	CreatedAt  string `json:"created_at"`
}

type ExportFolder struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	ParentID  *int64 `json:"parent_id"`
	SortOrder int    `json:"sort_order"`
}

type ExportTag struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type ExportPrompt struct {
	ID                int64           `json:"id"`
	Title             string          `json:"title"`
	UserPrompt        string          `json:"user_prompt"`
	Notes             string          `json:"notes"`
	FolderID          *int64          `json:"folder_id"`
	Tags              []string        `json:"tags"`
	Favorite          bool            `json:"favorite"`
	RememberVariables bool            `json:"remember_variables"`
	SortOrder         int             `json:"sort_order"`
	CreatedAt         string          `json:"created_at"`
	UpdatedAt         string          `json:"updated_at"`
	Versions          []ExportVersion `json:"versions"`
}

type ExportFile struct {
	App           string         `json:"app"`
	SchemaVersion int            `json:"schema_version"`
	ExportedAt    string         `json:"exported_at"`
	Folders       []ExportFolder `json:"folders"`
	Tags          []ExportTag    `json:"tags"`
	Prompts       []ExportPrompt `json:"prompts"`
}

type ImportCounts struct {
	Folders int `json:"folders"`
	Tags    int `json:"tags"`
	Prompts int `json:"prompts"`
}

type ImportResult struct {
	Mode     string       `json:"mode"`
	Imported ImportCounts `json:"imported"`
}

func (a *App) buildExport() (ExportFile, error) {
	out := ExportFile{
		App:           "promptmanager",
		SchemaVersion: 1,
		ExportedAt:    nowIso(),
		Folders:       []ExportFolder{},
		Tags:          []ExportTag{},
		Prompts:       []ExportPrompt{},
	}
	frows, err := a.db.Query(`SELECT id, name, parent_id, sort_order FROM folders ORDER BY id ASC`)
	if err != nil {
		return out, err
	}
	for frows.Next() {
		var f ExportFolder
		var parent sql.NullInt64
		if err := frows.Scan(&f.ID, &f.Name, &parent, &f.SortOrder); err != nil {
			_ = frows.Close()
			return out, err
		}
		f.ParentID = nullInt(parent)
		out.Folders = append(out.Folders, f)
	}
	_ = frows.Close()
	trows, err := a.db.Query(`SELECT id, name FROM tags ORDER BY id ASC`)
	if err != nil {
		return out, err
	}
	for trows.Next() {
		var t ExportTag
		if trows.Scan(&t.ID, &t.Name) == nil {
			out.Tags = append(out.Tags, t)
		}
	}
	_ = trows.Close()
	// tags by prompt sorted by name
	tagMap := map[int64][]string{}
	lrows, err := a.db.Query(`SELECT pt.prompt_id, t.name FROM prompt_tags pt JOIN tags t ON t.id = pt.tag_id ORDER BY t.name ASC`)
	if err != nil {
		return out, err
	}
	for lrows.Next() {
		var pid int64
		var name string
		if lrows.Scan(&pid, &name) == nil {
			tagMap[pid] = append(tagMap[pid], name)
		}
	}
	_ = lrows.Close()
	versions := map[int64][]ExportVersion{}
	vrows, err := a.db.Query(`SELECT prompt_id, version_no, title, user_prompt, notes, change_note, created_at FROM prompt_versions ORDER BY prompt_id ASC, version_no ASC`)
	if err != nil {
		return out, err
	}
	for vrows.Next() {
		var pid int64
		var v ExportVersion
		if vrows.Scan(&pid, &v.VersionNo, &v.Title, &v.UserPrompt, &v.Notes, &v.ChangeNote, &v.CreatedAt) == nil {
			versions[pid] = append(versions[pid], v)
		}
	}
	_ = vrows.Close()
	prows, err := a.db.Query(`SELECT id, title, user_prompt, notes, folder_id, favorite, remember_variables, sort_order, created_at, updated_at FROM prompts ORDER BY id ASC`)
	if err != nil {
		return out, err
	}
	for prows.Next() {
		var p ExportPrompt
		var folder sql.NullInt64
		var fav, remember int
		if err := prows.Scan(&p.ID, &p.Title, &p.UserPrompt, &p.Notes, &folder, &fav, &remember, &p.SortOrder, &p.CreatedAt, &p.UpdatedAt); err != nil {
			_ = prows.Close()
			return out, err
		}
		p.FolderID = nullInt(folder)
		p.Favorite = fav != 0
		p.RememberVariables = remember != 0
		p.Tags = tagMap[p.ID]
		if p.Tags == nil {
			p.Tags = []string{}
		}
		p.Versions = versions[p.ID]
		if p.Versions == nil {
			p.Versions = []ExportVersion{}
		}
		out.Prompts = append(out.Prompts, p)
	}
	_ = prows.Close()
	return out, nil
}

type importPromptInput struct {
	ID                *int64          `json:"id"`
	Title             *string         `json:"title"`
	UserPrompt        *string         `json:"user_prompt"`
	SystemPrompt      *string         `json:"system_prompt"`
	Notes             *string         `json:"notes"`
	FolderID          *int64          `json:"folder_id"`
	Tags              []string        `json:"tags"`
	Favorite          bool            `json:"favorite"`
	RememberVariables *bool           `json:"remember_variables"`
	SortOrder         *int            `json:"sort_order"`
	CreatedAt         *string         `json:"created_at"`
	UpdatedAt         *string         `json:"updated_at"`
	Versions          []ExportVersion `json:"versions"`
}

type importTagInput struct {
	ID   *int64  `json:"id"`
	Name *string `json:"name"`
}

type importFolderInput struct {
	ID        *int64  `json:"id"`
	Name      *string `json:"name"`
	ParentID  *int64  `json:"parent_id"`
	SortOrder *int    `json:"sort_order"`
}

func importFail(path, message string) *AppError {
	return &AppError{Status: 400, Code: "invalid_import", Details: []map[string]any{{"path": path, "message": message}}}
}

func validateImportTextLen(path, value string, max int) error {
	if n := utf8.RuneCountInString(value); n > max {
		return importFail(path, fmt.Sprintf("长度不能超过 %d 个字符（实际 %d）", max, n))
	}
	return nil
}

func (a *App) parseImportFile(data any) (ExportFile, error) {
	var out ExportFile
	raw, err := json.Marshal(data)
	if err != nil {
		return out, importFail("data", "无法解析导入数据")
	}
	var envelope struct {
		App           any                 `json:"app"`
		SchemaVersion any                 `json:"schema_version"`
		Folders       []importFolderInput `json:"folders"`
		Tags          []importTagInput    `json:"tags"`
		Prompts       []importPromptInput `json:"prompts"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return out, importFail("data", "导入文件结构不正确："+err.Error())
	}
	if s, ok := envelope.App.(string); !ok || s != "promptmanager" {
		return out, importFail("data.app", `必须是 "promptmanager"`)
	}
	sv, ok := envelope.SchemaVersion.(float64)
	if !ok || sv < 1 || sv != float64(int(sv)) {
		return out, importFail("data.schema_version", "必须是 >= 1 的整数")
	}
	if int(sv) > 1 {
		return out, importFail("data.schema_version", fmt.Sprintf("文件版本 %d 高于当前支持版本 1", int(sv)))
	}
	out.App = "promptmanager"
	out.SchemaVersion = 1
	folderIDs := map[int64]bool{}
	for _, f := range envelope.Folders {
		if f.ID == nil || *f.ID < 1 {
			return out, importFail("data.folders[].id", "必须是 >= 1 的整数 id")
		}
		if folderIDs[*f.ID] {
			return out, importFail("data.folders[].id", fmt.Sprintf("文件夹 id 重复：%d", *f.ID))
		}
		folderIDs[*f.ID] = true
		if f.Name == nil || strings.TrimSpace(*f.Name) == "" {
			return out, importFail("data.folders[].name", "文件夹名不能为空")
		}
		if err := validateImportTextLen("data.folders[].name", *f.Name, 200); err != nil {
			return out, err
		}
		sortOrder := 0
		if f.SortOrder != nil {
			sortOrder = *f.SortOrder
		}
		out.Folders = append(out.Folders, ExportFolder{ID: *f.ID, Name: *f.Name, ParentID: f.ParentID, SortOrder: sortOrder})
	}
	for _, f := range out.Folders {
		if f.ParentID != nil && !folderIDs[*f.ParentID] {
			return out, importFail("data.folders[].parent_id", fmt.Sprintf("父文件夹 %d 不在文件里", *f.ParentID))
		}
	}
	tagIDs := map[int64]bool{}
	tagNames := map[string]bool{}
	for _, t := range envelope.Tags {
		if t.ID == nil || *t.ID < 1 {
			return out, importFail("data.tags[].id", "必须是 >= 1 的整数 id")
		}
		if tagIDs[*t.ID] {
			return out, importFail("data.tags[].id", fmt.Sprintf("标签 id 重复：%d", *t.ID))
		}
		tagIDs[*t.ID] = true
		if t.Name == nil || strings.TrimSpace(*t.Name) == "" {
			return out, importFail("data.tags[].name", "标签名不能为空")
		}
		if err := validateImportTextLen("data.tags[].name", *t.Name, 64); err != nil {
			return out, err
		}
		if tagNames[*t.Name] {
			return out, importFail("data.tags[].name", "标签名重复："+*t.Name)
		}
		tagNames[*t.Name] = true
		out.Tags = append(out.Tags, ExportTag{ID: *t.ID, Name: *t.Name})
	}
	promptIDs := map[int64]bool{}
	now := nowIso()
	for _, p := range envelope.Prompts {
		if p.ID == nil || *p.ID < 1 {
			return out, importFail("data.prompts[].id", "必须是 >= 1 的整数 id")
		}
		if promptIDs[*p.ID] {
			return out, importFail("data.prompts[].id", fmt.Sprintf("prompt id 重复：%d", *p.ID))
		}
		promptIDs[*p.ID] = true
		if p.FolderID != nil && !folderIDs[*p.FolderID] {
			return out, importFail("data.prompts[].folder_id", fmt.Sprintf("folder_id %d 不在文件的 folders 里", *p.FolderID))
		}
		if p.Title == nil {
			return out, importFail("data.prompts[].title", "缺少 title：导入不允许静默补成空串")
		}
		if p.UserPrompt == nil {
			return out, importFail("data.prompts[].user_prompt", "缺少 user_prompt：导入不允许静默补成空串")
		}
		if err := validateImportTextLen("data.prompts[].title", *p.Title, 500); err != nil {
			return out, err
		}
		if err := validateImportTextLen("data.prompts[].user_prompt", *p.UserPrompt, 200000); err != nil {
			return out, err
		}
		if p.Notes != nil {
			if err := validateImportTextLen("data.prompts[].notes", *p.Notes, 200000); err != nil {
				return out, err
			}
		}
		if len(p.Tags) > 50 {
			return out, importFail("data.prompts[].tags", "标签最多 50 个")
		}
		seenTags := map[string]bool{}
		tags := make([]string, 0, len(p.Tags))
		for _, tag := range p.Tags {
			if strings.TrimSpace(tag) == "" {
				return out, importFail("data.prompts[].tags[]", "标签名不能为空")
			}
			if err := validateImportTextLen("data.prompts[].tags[]", tag, 64); err != nil {
				return out, err
			}
			if !seenTags[tag] {
				seenTags[tag] = true
				tags = append(tags, tag)
			}
		}
		sort.Strings(tags)
		if len(p.Versions) == 0 {
			return out, importFail("data.prompts[].versions", "至少要有一个版本")
		}
		remember := true
		if p.RememberVariables != nil {
			remember = *p.RememberVariables
		}
		sortOrder := 0
		if p.SortOrder != nil {
			sortOrder = *p.SortOrder
		}
		seenVersionNos := map[int]bool{}
		versions := make([]ExportVersion, 0, len(p.Versions))
		for _, v := range p.Versions {
			if v.VersionNo < 1 {
				return out, importFail("data.prompts[].versions[].version_no", "必须是 >= 1 的整数")
			}
			if seenVersionNos[v.VersionNo] {
				return out, importFail("data.prompts[].versions[].version_no", fmt.Sprintf("版本号重复：%d（同一个 prompt 的版本号必须唯一）", v.VersionNo))
			}
			seenVersionNos[v.VersionNo] = true
			if err := validateImportTextLen("data.prompts[].versions[].title", v.Title, 500); err != nil {
				return out, err
			}
			if err := validateImportTextLen("data.prompts[].versions[].user_prompt", v.UserPrompt, 200000); err != nil {
				return out, err
			}
			if err := validateImportTextLen("data.prompts[].versions[].notes", v.Notes, 200000); err != nil {
				return out, err
			}
			if err := validateImportTextLen("data.prompts[].versions[].change_note", v.ChangeNote, 30); err != nil {
				return out, err
			}
			if v.CreatedAt == "" {
				v.CreatedAt = now
			}
			versions = append(versions, v)
		}
		sort.Slice(versions, func(i, j int) bool { return versions[i].VersionNo < versions[j].VersionNo })
		ep := ExportPrompt{
			ID: *p.ID, Title: *p.Title, UserPrompt: *p.UserPrompt,
			Notes:             derefStr(p.Notes),
			FolderID:          p.FolderID,
			Tags:              tags,
			Favorite:          p.Favorite,
			RememberVariables: remember,
			SortOrder:         sortOrder,
			CreatedAt:         derefFallback(p.CreatedAt, now),
			UpdatedAt:         derefFallback(p.UpdatedAt, now),
			Versions:          versions,
		}
		out.Prompts = append(out.Prompts, ep)
	}
	return out, nil
}

func derefStr(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
func derefFallback(v *string, fallback string) string {
	if v == nil {
		return fallback
	}
	return *v
}

func importVersionNote(note string, versionNo int) string {
	note = strings.TrimSpace(note)
	if note != "" {
		return note
	}
	if versionNo == 1 {
		return "初始版本"
	}
	return "导入版本"
}

func maxVersionNo(versions []ExportVersion) int {
	max := 1
	for _, v := range versions {
		if v.VersionNo > max {
			max = v.VersionNo
		}
	}
	return max
}

func foldersParentsFirst(folders []ExportFolder) ([]ExportFolder, error) {
	remaining := append([]ExportFolder{}, folders...)
	sort.Slice(remaining, func(i, j int) bool { return remaining[i].ID < remaining[j].ID })
	placed := map[int64]bool{}
	sorted := []ExportFolder{}
	for len(remaining) > 0 {
		next := []ExportFolder{}
		progressed := false
		for _, f := range remaining {
			if f.ParentID == nil || placed[*f.ParentID] {
				sorted = append(sorted, f)
				placed[f.ID] = true
				progressed = true
			} else {
				next = append(next, f)
			}
		}
		if !progressed {
			return nil, importFail("data.folders", "parent_id 存在环或引用了不存在的父（无法确定插入顺序）")
		}
		remaining = next
	}
	return sorted, nil
}

func (a *App) importData(mode string, data any) (ImportResult, error) {
	if mode != "replace" && mode != "merge" {
		return ImportResult{}, importFail("mode", fmt.Sprintf(`mode 必须是 "replace" 或 "merge"`))
	}
	file, err := a.parseImportFile(data)
	if err != nil {
		return ImportResult{}, err
	}
	if mode == "replace" {
		return a.replaceImport(file)
	}
	return a.mergeImport(file)
}

func (a *App) replaceImport(file ExportFile) (ImportResult, error) {
	now := nowIso()
	ordered, err := foldersParentsFirst(file.Folders)
	if err != nil {
		return ImportResult{}, err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return ImportResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := execAll(tx,
		`DELETE FROM prompt_tags`, `DELETE FROM prompt_versions`, `DELETE FROM prompts`, `DELETE FROM tags`,
		`DELETE FROM llm_pending_actions`, `DELETE FROM llm_messages`, `DELETE FROM llm_conversations`,
	); err != nil {
		return ImportResult{}, mapConstraintErr(err)
	}
	// Delete folders leaf-first (self-referencing FK RESTRICT).
	for {
		res, err := tx.Exec(`DELETE FROM folders WHERE id NOT IN (SELECT parent_id FROM folders WHERE parent_id IS NOT NULL)`)
		if err != nil {
			return ImportResult{}, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			break
		}
	}
	for _, f := range ordered {
		if _, err := tx.Exec(`INSERT INTO folders (id, name, parent_id, sort_order, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			f.ID, f.Name, f.ParentID, f.SortOrder, now, now); err != nil {
			return ImportResult{}, mapConstraintErr(err)
		}
	}
	for _, t := range file.Tags {
		if _, err := tx.Exec(`INSERT INTO tags (id, name, created_at, updated_at) VALUES (?, ?, ?, ?)`, t.ID, t.Name, now, now); err != nil {
			return ImportResult{}, mapConstraintErr(err)
		}
	}
	tagIDByName := map[string]int64{}
	var nextTagID int64 = 1
	for _, t := range file.Tags {
		tagIDByName[t.Name] = t.ID
		if t.ID >= nextTagID {
			nextTagID = t.ID + 1
		}
	}
	autoTags := 0
	prompts := append([]ExportPrompt{}, file.Prompts...)
	sort.Slice(prompts, func(i, j int) bool { return prompts[i].ID < prompts[j].ID })
	for _, p := range prompts {
		fav, remember := 0, 0
		if p.Favorite {
			fav = 1
		}
		if p.RememberVariables {
			remember = 1
		}
		if _, err := tx.Exec(`INSERT INTO prompts (id, title, user_prompt, system_prompt, notes, folder_id, favorite, remember_variables, sort_order, version_no, created_at, updated_at)
			VALUES (?, ?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?)`, p.ID, p.Title, p.UserPrompt, p.Notes, p.FolderID, fav, remember, p.SortOrder, maxVersionNo(p.Versions), p.CreatedAt, p.UpdatedAt); err != nil {
			return ImportResult{}, mapConstraintErr(err)
		}
		for _, v := range p.Versions {
			if _, err := tx.Exec(`INSERT INTO prompt_versions (prompt_id, version_no, title, user_prompt, system_prompt, notes, change_note, created_at)
				VALUES (?, ?, ?, ?, '', ?, ?, ?)`, p.ID, v.VersionNo, v.Title, v.UserPrompt, v.Notes, importVersionNote(v.ChangeNote, v.VersionNo), v.CreatedAt); err != nil {
				return ImportResult{}, mapConstraintErr(err)
			}
		}
		if err := pruneVersions(tx, p.ID); err != nil {
			return ImportResult{}, err
		}
		for _, name := range p.Tags {
			tagID, ok := tagIDByName[name]
			if !ok {
				tagID = nextTagID
				nextTagID++
				tagIDByName[name] = tagID
				if _, err := tx.Exec(`INSERT INTO tags (id, name, created_at, updated_at) VALUES (?, ?, ?, ?)`, tagID, name, now, now); err != nil {
					return ImportResult{}, mapConstraintErr(err)
				}
				autoTags++
			}
			_, _ = tx.Exec(`INSERT OR IGNORE INTO prompt_tags (prompt_id, tag_id) VALUES (?, ?)`, p.ID, tagID)
		}
	}
	if err := tx.Commit(); err != nil {
		return ImportResult{}, err
	}
	return ImportResult{Mode: "replace", Imported: ImportCounts{Folders: len(file.Folders), Tags: len(file.Tags) + autoTags, Prompts: len(file.Prompts)}}, nil
}

func (a *App) mergeImport(file ExportFile) (ImportResult, error) {
	now := nowIso()
	ordered, err := foldersParentsFirst(file.Folders)
	if err != nil {
		return ImportResult{}, err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return ImportResult{}, err
	}
	defer func() { _ = tx.Rollback() }()
	folderMap := map[int64]int64{}
	createdFolders, createdTags := 0, 0
	for _, f := range ordered {
		var localParent *int64
		if f.ParentID != nil {
			if mapped, ok := folderMap[*f.ParentID]; ok {
				localParent = &mapped
			}
		}
		var existing int64
		var errLookup error
		if localParent == nil {
			errLookup = tx.QueryRow(`SELECT id FROM folders WHERE name = ? AND parent_id IS NULL`, f.Name).Scan(&existing)
		} else {
			errLookup = tx.QueryRow(`SELECT id FROM folders WHERE name = ? AND parent_id = ?`, f.Name, *localParent).Scan(&existing)
		}
		if errLookup == nil {
			folderMap[f.ID] = existing
			continue
		}
		if !errors.Is(errLookup, sql.ErrNoRows) {
			return ImportResult{}, errLookup
		}
		res, err := tx.Exec(`INSERT INTO folders (name, parent_id, sort_order, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			f.Name, localParent, f.SortOrder, now, now)
		if err != nil {
			return ImportResult{}, mapConstraintErr(err)
		}
		id, _ := res.LastInsertId()
		folderMap[f.ID] = id
		createdFolders++
	}
	tagIDByName := map[string]int64{}
	for _, t := range file.Tags {
		var existing int64
		err := tx.QueryRow(`SELECT id FROM tags WHERE name = ?`, t.Name).Scan(&existing)
		if err == nil {
			tagIDByName[t.Name] = existing
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return ImportResult{}, err
		}
		res, err := tx.Exec(`INSERT INTO tags (name, created_at, updated_at) VALUES (?, ?, ?)`, t.Name, now, now)
		if err != nil {
			return ImportResult{}, mapConstraintErr(err)
		}
		id, _ := res.LastInsertId()
		tagIDByName[t.Name] = id
		createdTags++
	}
	prompts := append([]ExportPrompt{}, file.Prompts...)
	sort.Slice(prompts, func(i, j int) bool { return prompts[i].ID < prompts[j].ID })
	for _, p := range prompts {
		var localFolder *int64
		if p.FolderID != nil {
			if mapped, ok := folderMap[*p.FolderID]; ok {
				localFolder = &mapped
			}
		}
		fav, remember := 0, 0
		if p.Favorite {
			fav = 1
		}
		if p.RememberVariables {
			remember = 1
		}
		res, err := tx.Exec(`INSERT INTO prompts (title, user_prompt, system_prompt, notes, folder_id, favorite, remember_variables, sort_order, version_no, created_at, updated_at)
			VALUES (?, ?, '', ?, ?, ?, ?, ?, ?, ?, ?)`, p.Title, p.UserPrompt, p.Notes, localFolder, fav, remember, p.SortOrder, maxVersionNo(p.Versions), p.CreatedAt, p.UpdatedAt)
		if err != nil {
			return ImportResult{}, mapConstraintErr(err)
		}
		newID, _ := res.LastInsertId()
		for _, v := range p.Versions {
			if _, err := tx.Exec(`INSERT INTO prompt_versions (prompt_id, version_no, title, user_prompt, system_prompt, notes, change_note, created_at)
				VALUES (?, ?, ?, ?, '', ?, ?, ?)`, newID, v.VersionNo, v.Title, v.UserPrompt, v.Notes, importVersionNote(v.ChangeNote, v.VersionNo), v.CreatedAt); err != nil {
				return ImportResult{}, mapConstraintErr(err)
			}
		}
		if err := pruneVersions(tx, newID); err != nil {
			return ImportResult{}, err
		}
		for _, name := range p.Tags {
			tagID, ok := tagIDByName[name]
			if !ok {
				var existing int64
				errLookup := tx.QueryRow(`SELECT id FROM tags WHERE name = ?`, name).Scan(&existing)
				if errLookup == nil {
					tagID = existing
				} else {
					r, err := tx.Exec(`INSERT INTO tags (name, created_at, updated_at) VALUES (?, ?, ?)`, name, now, now)
					if err != nil {
						return ImportResult{}, mapConstraintErr(err)
					}
					tagID, _ = r.LastInsertId()
					createdTags++
				}
				tagIDByName[name] = tagID
			}
			_, _ = tx.Exec(`INSERT OR IGNORE INTO prompt_tags (prompt_id, tag_id) VALUES (?, ?)`, newID, tagID)
		}
	}
	if err := tx.Commit(); err != nil {
		return ImportResult{}, err
	}
	return ImportResult{Mode: "merge", Imported: ImportCounts{Folders: createdFolders, Tags: createdTags, Prompts: len(file.Prompts)}}, nil
}
