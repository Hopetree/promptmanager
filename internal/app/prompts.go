package app

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/pmezard/go-difflib/difflib"
)

type Folder struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	ParentID  *int64 `json:"parent_id"`
	SortOrder int    `json:"sort_order"`
}

type Tag struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type Prompt struct {
	ID           int64    `json:"id"`
	Title        string   `json:"title"`
	UserPrompt   string   `json:"user_prompt"`
	SystemPrompt string   `json:"-"` // 已弃用：仅保留列数据兼容，不对外暴露、不参与渲染
	Notes        string   `json:"notes"`
	FolderID     *int64   `json:"folder_id"`
	Tags         []string `json:"tags"`
	Favorite     bool     `json:"favorite"`
	// FR-127: 是否记住此提示词的变量值（变量值本身只存浏览器 localStorage）
	RememberVariables bool   `json:"remember_variables"`
	CreatedAt         string `json:"created_at"`
	UpdatedAt         string `json:"updated_at"`
	VersionNo         int    `json:"version_no"`
}

type PromptListResult struct {
	Total  int      `json:"total"`
	Limit  int      `json:"limit"`
	Offset int      `json:"offset"`
	Items  []Prompt `json:"items"`
}

type VersionSummary struct {
	VersionNo  int    `json:"version_no"`
	CreatedAt  string `json:"created_at"`
	Title      string `json:"title"`
	ChangeNote string `json:"change_note"`
}

type PromptInput struct {
	Title             *string
	UserPrompt        *string
	Notes             *string
	FolderIDSet       bool
	FolderID          *int64
	TagsSet           bool
	Tags              []string
	Favorite          *bool
	RememberVariables *bool
	ChangeNote        *string
}

type ListParams struct {
	Q        string
	FolderID *int64
	Tag      *string
	Favorite *bool
	Sort     string
	Limit    int
	Offset   int
}

func changeNoteFromInput(in PromptInput, fallback string) string {
	if in.ChangeNote == nil {
		return fallback
	}
	note := strings.TrimSpace(*in.ChangeNote)
	if note == "" {
		return fallback
	}
	return note
}

func (a *App) folderExists(id int64) bool {
	var one int
	return a.db.QueryRow(`SELECT 1 FROM folders WHERE id = ?`, id).Scan(&one) == nil
}

// folderExistsTx 与 folderExists 语义一致，但复用调用方已开启的事务连接。
// db 只有 1 个连接（SetMaxOpenConns(1)），事务内不能再走 a.db，否则会永久等待连接。
func folderExistsTx(tx *sql.Tx, id int64) bool {
	var one int
	return tx.QueryRow(`SELECT 1 FROM folders WHERE id = ?`, id).Scan(&one) == nil
}

func (a *App) normalizeTags(raw []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, tag := range raw {
		name := strings.TrimSpace(tag)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}

func parsePromptInput(raw map[string]json.RawMessage) (PromptInput, error) {
	var in PromptInput
	for key, value := range raw {
		switch key {
		case "title", "user_prompt", "notes":
			var s string
			if err := json.Unmarshal(value, &s); err != nil {
				return in, invalidBody(map[string]any{"path": key, "message": "必须是字符串"})
			}
			limit := 200000
			if key == "title" {
				limit = 500
			}
			if utf8.RuneCountInString(s) > limit {
				return in, invalidBody(map[string]any{"path": key, "message": fmt.Sprintf("长度不能超过 %d 个字符", limit)})
			}
			switch key {
			case "title":
				in.Title = &s
			case "user_prompt":
				in.UserPrompt = &s
			case "notes":
				in.Notes = &s
			}
		case "folder_id":
			in.FolderIDSet = true
			if string(value) == "null" {
				in.FolderID = nil
			} else {
				var id int64
				if err := json.Unmarshal(value, &id); err != nil || id < 1 {
					return in, invalidBody(map[string]any{"path": "folder_id", "message": "必须是 >= 1 的整数或 null"})
				}
				in.FolderID = &id
			}
		case "tags":
			var tags []string
			if err := json.Unmarshal(value, &tags); err != nil || len(tags) > 50 {
				return in, invalidBody(map[string]any{"path": "tags", "message": "必须是字符串数组（最多 50 个）"})
			}
			for _, tag := range tags {
				if utf8.RuneCountInString(tag) > 64 {
					return in, invalidBody(map[string]any{"path": "tags", "message": "标签名不能超过 64 个字符"})
				}
			}
			in.TagsSet = true
			in.Tags = tags
		case "favorite":
			var b bool
			if err := json.Unmarshal(value, &b); err != nil {
				return in, invalidBody(map[string]any{"path": "favorite", "message": "必须是布尔值"})
			}
			in.Favorite = &b
		case "remember_variables":
			var b bool
			if err := json.Unmarshal(value, &b); err != nil {
				return in, invalidBody(map[string]any{"path": "remember_variables", "message": "必须是布尔值"})
			}
			in.RememberVariables = &b
		case "change_note":
			var note string
			if err := json.Unmarshal(value, &note); err != nil {
				return in, invalidBody(map[string]any{"path": "change_note", "message": "必须是字符串"})
			}
			if utf8.RuneCountInString(note) > 30 {
				return in, invalidBody(map[string]any{"path": "change_note", "message": "版本备注不能超过 30 字（请简短说明本次改了什么）"})
			}
			in.ChangeNote = &note
		default:
			return in, invalidBody(map[string]any{"path": key, "message": "不允许的字段"})
		}
	}
	return in, nil
}

func (a *App) tagsByPrompt(ids []int64) map[int64][]string {
	out := map[int64][]string{}
	if len(ids) == 0 {
		return out
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := a.db.Query(`SELECT pt.prompt_id, t.name FROM prompt_tags pt JOIN tags t ON t.id = pt.tag_id
		WHERE pt.prompt_id IN (`+placeholders+`) ORDER BY t.name ASC`, args...)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var pid int64
		var name string
		if rows.Scan(&pid, &name) == nil {
			out[pid] = append(out[pid], name)
		}
	}
	return out
}

const promptColumns = `p.id, p.title, p.user_prompt, p.notes, p.folder_id, p.favorite,
	p.remember_variables, p.created_at, p.updated_at, p.version_no`

func scanPrompt(s scanner) (Prompt, error) {
	var p Prompt
	var folderID sql.NullInt64
	var favorite, remember int
	err := s.Scan(&p.ID, &p.Title, &p.UserPrompt, &p.Notes, &folderID, &favorite,
		&remember, &p.CreatedAt, &p.UpdatedAt, &p.VersionNo)
	if err != nil {
		return p, err
	}
	p.FolderID = nullInt(folderID)
	p.Favorite = favorite != 0
	p.RememberVariables = remember != 0
	p.Tags = []string{}
	return p, nil
}

func (a *App) getPrompt(id int64) (*Prompt, error) {
	row := a.db.QueryRow(`SELECT `+promptColumns+` FROM prompts p WHERE p.id = ?`, id)
	p, err := scanPrompt(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	p.Tags = a.tagsByPrompt([]int64{p.ID})[p.ID]
	if p.Tags == nil {
		p.Tags = []string{}
	}
	return &p, nil
}

func (a *App) descendantFolderIDs(rootID int64) []int64 {
	rows, err := a.db.Query(`WITH RECURSIVE sub(id) AS (
		SELECT ? UNION ALL SELECT f.id FROM folders f JOIN sub ON f.parent_id = sub.id
	) SELECT id FROM sub`, rootID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []int64{}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out = append(out, id)
		}
	}
	return out
}

func ftsMatchExpression(q string) string {
	return `"` + strings.ReplaceAll(strings.TrimSpace(q), `"`, `""`) + `"`
}

func escapeLike(v string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(v)
}

func (a *App) listPrompts(params ListParams) (PromptListResult, error) {
	where := []string{"1=1"}
	args := []any{}
	q := strings.TrimSpace(params.Q)
	if q != "" {
		if utf8.RuneCountInString(q) >= 3 {
			where = append(where, `p.id IN (SELECT rowid FROM prompts_fts WHERE prompts_fts MATCH ?)`)
			args = append(args, ftsMatchExpression(q))
		} else {
			like := "%" + escapeLike(q) + "%"
			where = append(where, `(p.title LIKE ? ESCAPE '\' OR p.user_prompt LIKE ? ESCAPE '\' OR p.notes LIKE ? ESCAPE '\')`)
			args = append(args, like, like, like)
		}
	}
	if params.FolderID != nil {
		ids := a.descendantFolderIDs(*params.FolderID)
		if len(ids) == 0 {
			where = append(where, "0=1")
		} else {
			placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
			where = append(where, "p.folder_id IN ("+placeholders+")")
			for _, id := range ids {
				args = append(args, id)
			}
		}
	}
	if params.Tag != nil && *params.Tag != "" {
		where = append(where, `p.id IN (SELECT pt.prompt_id FROM prompt_tags pt JOIN tags t ON t.id = pt.tag_id WHERE t.name = ?)`)
		args = append(args, *params.Tag)
	}
	if params.Favorite != nil && *params.Favorite {
		where = append(where, "p.favorite = 1")
	}
	whereSQL := strings.Join(where, " AND ")
	var total int
	if err := a.db.QueryRow(`SELECT COUNT(*) FROM prompts p WHERE `+whereSQL, args...).Scan(&total); err != nil {
		return PromptListResult{}, err
	}
	orderBy := "p.updated_at DESC, p.id DESC"
	switch params.Sort {
	case "custom":
		orderBy = "p.sort_order ASC, p.id ASC"
	}
	queryArgs := append(append([]any{}, args...), params.Limit, params.Offset)
	rows, err := a.db.Query(`SELECT `+promptColumns+` FROM prompts p WHERE `+whereSQL+` ORDER BY `+orderBy+` LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return PromptListResult{}, err
	}
	defer rows.Close()
	items := []Prompt{}
	ids := []int64{}
	for rows.Next() {
		p, err := scanPrompt(rows)
		if err != nil {
			return PromptListResult{}, err
		}
		items = append(items, p)
		ids = append(ids, p.ID)
	}
	tagMap := a.tagsByPrompt(ids)
	for i := range items {
		if tags := tagMap[items[i].ID]; tags != nil {
			items[i].Tags = tags
		}
	}
	return PromptListResult{Total: total, Limit: params.Limit, Offset: params.Offset, Items: items}, nil
}

func findOrCreateTag(tx *sql.Tx, name, now string) (int64, error) {
	var id int64
	err := tx.QueryRow(`SELECT id FROM tags WHERE name = ?`, name).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	res, err := tx.Exec(`INSERT INTO tags (name, created_at, updated_at) VALUES (?, ?, ?)`, name, now, now)
	if err != nil {
		// race fallback
		if e2 := tx.QueryRow(`SELECT id FROM tags WHERE name = ?`, name).Scan(&id); e2 == nil {
			return id, nil
		}
		return 0, err
	}
	return res.LastInsertId()
}

func pruneVersions(tx *sql.Tx, promptID int64) error {
	_, err := tx.Exec(`DELETE FROM prompt_versions WHERE prompt_id = ? AND version_no NOT IN (
		SELECT version_no FROM prompt_versions WHERE prompt_id = ? ORDER BY version_no DESC LIMIT 10
	)`, promptID, promptID)
	return err
}

func (a *App) createPrompt(in PromptInput) (Prompt, error) {
	title := ""
	if in.Title != nil {
		title = *in.Title
	}
	userPrompt := ""
	if in.UserPrompt != nil {
		userPrompt = *in.UserPrompt
	}
	// system_prompt 列已弃用：新数据始终为空串（保留列只为旧库兼容）。
	systemPrompt := ""
	notes := ""
	if in.Notes != nil {
		notes = *in.Notes
	}
	if in.FolderIDSet && in.FolderID != nil && !a.folderExists(*in.FolderID) {
		return Prompt{}, invalidBody(map[string]any{"path": "folder_id", "message": "文件夹不存在"})
	}
	favorite := 0
	if in.Favorite != nil && *in.Favorite {
		favorite = 1
	}
	remember := 1
	if in.RememberVariables != nil && !*in.RememberVariables {
		remember = 0
	}
	now := nowIso()
	tx, err := a.db.Begin()
	if err != nil {
		return Prompt{}, err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`INSERT INTO prompts (title, user_prompt, system_prompt, notes, folder_id, favorite, remember_variables, version_no, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`, title, userPrompt, systemPrompt, notes, in.FolderID, favorite, remember, now, now)
	if err != nil {
		return Prompt{}, mapConstraintErr(err)
	}
	id, _ := res.LastInsertId()
	createNote := changeNoteFromInput(in, "初始版本")
	if _, err := tx.Exec(`INSERT INTO prompt_versions (prompt_id, version_no, title, user_prompt, system_prompt, notes, change_note, created_at)
		VALUES (?, 1, ?, ?, ?, ?, ?, ?)`, id, title, userPrompt, systemPrompt, notes, createNote, now); err != nil {
		return Prompt{}, err
	}
	if in.TagsSet {
		for _, name := range a.normalizeTags(in.Tags) {
			tagID, err := findOrCreateTag(tx, name, now)
			if err != nil {
				return Prompt{}, mapConstraintErr(err)
			}
			_, _ = tx.Exec(`INSERT OR IGNORE INTO prompt_tags (prompt_id, tag_id) VALUES (?, ?)`, id, tagID)
		}
	}
	if err := tx.Commit(); err != nil {
		return Prompt{}, mapConstraintErr(err)
	}
	p, err := a.getPrompt(id)
	if err != nil || p == nil {
		return Prompt{}, errors.New("创建后无法回读 prompt")
	}
	return *p, nil
}

func mapConstraintErr(err error) error {
	if err == nil {
		return nil
	}
	msg := strings.ToLower(err.Error())
	if strings.Contains(msg, "constraint") {
		return invalidBody(map[string]any{"path": "body", "message": "数据约束冲突：" + err.Error()})
	}
	return err
}

func (a *App) updatePrompt(id int64, in PromptInput) (Prompt, error) {
	now := nowIso()
	tx, err := a.db.Begin()
	if err != nil {
		return Prompt{}, err
	}
	defer func() { _ = tx.Rollback() }()

	curRow := tx.QueryRow(`SELECT `+promptColumns+` FROM prompts p WHERE p.id = ?`, id)
	cur, err := scanPrompt(curRow)
	if errors.Is(err, sql.ErrNoRows) {
		return Prompt{}, notFound()
	}
	if err != nil {
		return Prompt{}, err
	}
	next := cur
	if in.Title != nil {
		next.Title = *in.Title
	}
	if in.UserPrompt != nil {
		next.UserPrompt = *in.UserPrompt
	}
	if in.Notes != nil {
		next.Notes = *in.Notes
	}
	if in.FolderIDSet {
		if in.FolderID != nil && !folderExistsTx(tx, *in.FolderID) {
			return Prompt{}, invalidBody(map[string]any{"path": "folder_id", "message": "文件夹不存在"})
		}
		next.FolderID = in.FolderID
	}
	if in.Favorite != nil {
		next.Favorite = *in.Favorite
	}
	if in.RememberVariables != nil {
		next.RememberVariables = *in.RememberVariables
	}
	// FR-129: version_no / updated_at only change when content fields (title, user_prompt, notes)
	// really change. Metadata (folder/tags/favorite/remember_variables) never creates a version.
	contentChanged := cur.Title != next.Title || cur.UserPrompt != next.UserPrompt || cur.Notes != next.Notes
	if contentChanged {
		next.VersionNo = cur.VersionNo + 1
		next.UpdatedAt = now
	} else {
		next.VersionNo = cur.VersionNo
		next.UpdatedAt = cur.UpdatedAt
	}
	fav := 0
	if next.Favorite {
		fav = 1
	}
	remember := 0
	if next.RememberVariables {
		remember = 1
	}
	if _, err := tx.Exec(`UPDATE prompts SET title=?, user_prompt=?, system_prompt='', notes=?, folder_id=?, favorite=?, remember_variables=?, version_no=?, updated_at=? WHERE id=?`,
		next.Title, next.UserPrompt, next.Notes, next.FolderID, fav, remember, next.VersionNo, next.UpdatedAt, id); err != nil {
		return Prompt{}, mapConstraintErr(err)
	}
	if contentChanged {
		updateNote := changeNoteFromInput(in, "更新提示词")
		if _, err := tx.Exec(`INSERT INTO prompt_versions (prompt_id, version_no, title, user_prompt, system_prompt, notes, change_note, created_at)
			VALUES (?, ?, ?, ?, '', ?, ?, ?)`, id, next.VersionNo, next.Title, next.UserPrompt, next.Notes, updateNote, now); err != nil {
			return Prompt{}, err
		}
		if err := pruneVersions(tx, id); err != nil {
			return Prompt{}, err
		}
	}
	if in.TagsSet {
		if _, err := tx.Exec(`DELETE FROM prompt_tags WHERE prompt_id = ?`, id); err != nil {
			return Prompt{}, err
		}
		for _, name := range a.normalizeTags(in.Tags) {
			tagID, err := findOrCreateTag(tx, name, now)
			if err != nil {
				return Prompt{}, mapConstraintErr(err)
			}
			_, _ = tx.Exec(`INSERT OR IGNORE INTO prompt_tags (prompt_id, tag_id) VALUES (?, ?)`, id, tagID)
		}
	}
	if err := tx.Commit(); err != nil {
		return Prompt{}, mapConstraintErr(err)
	}
	p, err := a.getPrompt(id)
	if err != nil || p == nil {
		return Prompt{}, notFound()
	}
	return *p, nil
}

func (a *App) deletePrompt(id int64) error {
	res, err := a.db.Exec(`DELETE FROM prompts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return notFound()
	}
	return nil
}

func validateIDs(ids []int64) error {
	if len(ids) == 0 {
		return invalidBody(map[string]any{"path": "ids", "message": "ids 不得为空"})
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if seen[id] {
			return invalidBody(map[string]any{"path": "ids", "message": fmt.Sprintf("ids 不得重复：%d", id)})
		}
		seen[id] = true
	}
	return nil
}

func (a *App) bulkPrompts(action string, ids []int64, folderIDSet bool, folderID *int64) (map[string]any, error) {
	if err := validateIDs(ids); err != nil {
		return nil, err
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := a.db.Query(`SELECT id FROM prompts WHERE id IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, err
	}
	known := map[int64]bool{}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			known[id] = true
		}
	}
	_ = rows.Close()
	for _, id := range ids {
		if !known[id] {
			return nil, invalidBody(map[string]any{"path": "ids", "message": fmt.Sprintf("以下 prompt id 不存在：%d", id)})
		}
	}
	if action == "move" {
		if !folderIDSet {
			return nil, invalidBody(map[string]any{"path": "folder_id", "message": "move 必须提供 folder_id（null = 未归类）"})
		}
		if folderID != nil && !a.folderExists(*folderID) {
			return nil, invalidBody(map[string]any{"path": "folder_id", "message": fmt.Sprintf("文件夹 %d 不存在", *folderID)})
		}
	}
	if action != "favorite" && action != "move" && action != "delete" {
		return nil, invalidBody(map[string]any{"path": "action", "message": "action 只能是 favorite / move / delete"})
	}
	tx, err := a.db.Begin()
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if action == "delete" {
		if _, err := tx.Exec(`DELETE FROM prompts WHERE id IN (`+placeholders+`)`, args...); err != nil {
			return nil, err
		}
	} else {
		// FR-129: favorite / move are metadata operations: never create a version or touch updated_at.
		for _, id := range ids {
			if action == "favorite" {
				if _, err := tx.Exec(`UPDATE prompts SET favorite=1 WHERE id=?`, id); err != nil {
					return nil, err
				}
			} else {
				if _, err := tx.Exec(`UPDATE prompts SET folder_id=? WHERE id=?`, folderID, id); err != nil {
					return nil, err
				}
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return map[string]any{"action": action, "affected": len(ids)}, nil
}

func (a *App) reorderPrompts(ids []int64) error {
	if err := validateIDs(ids); err != nil {
		return err
	}
	placeholders := strings.TrimRight(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := a.db.Query(`SELECT id, sort_order FROM prompts WHERE id IN (`+placeholders+`) ORDER BY sort_order ASC, id ASC`, args...)
	if err != nil {
		return err
	}
	type ps struct {
		id   int64
		sort int
	}
	var list []ps
	known := map[int64]bool{}
	for rows.Next() {
		var p ps
		if rows.Scan(&p.id, &p.sort) == nil {
			list = append(list, p)
			known[p.id] = true
		}
	}
	_ = rows.Close()
	for _, id := range ids {
		if !known[id] {
			return invalidBody(map[string]any{"path": "ids", "message": fmt.Sprintf("以下 prompt id 不存在：%d", id)})
		}
	}
	slots := map[int]int{}
	distinct := true
	for _, p := range list {
		if _, ok := slots[p.sort]; ok {
			distinct = false
		}
		slots[p.sort] = 1
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if distinct {
		for i, id := range ids {
			if _, err := tx.Exec(`UPDATE prompts SET sort_order = ? WHERE id = ?`, list[i].sort, id); err != nil {
				return err
			}
		}
	} else {
		// Normalize global order, then place new ids into the positions they occupied.
		allRows, err := tx.Query(`SELECT id FROM prompts ORDER BY sort_order ASC, id ASC`)
		if err != nil {
			return err
		}
		var all []int64
		for allRows.Next() {
			var id int64
			if allRows.Scan(&id) == nil {
				all = append(all, id)
			}
		}
		_ = allRows.Close()
		want := map[int64]bool{}
		for _, id := range ids {
			want[id] = true
		}
		var positions []int
		for i, id := range all {
			if want[id] {
				positions = append(positions, i)
			}
		}
		next := append([]int64{}, all...)
		for i, id := range ids {
			if i < len(positions) {
				next[positions[i]] = id
			}
		}
		for i, id := range next {
			if _, err := tx.Exec(`UPDATE prompts SET sort_order = ? WHERE id = ?`, i+1, id); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func (a *App) listVersions(promptID int64) ([]VersionSummary, error) {
	if p, _ := a.getPrompt(promptID); p == nil {
		return nil, notFound()
	}
	rows, err := a.db.Query(`SELECT version_no, created_at, title, change_note FROM prompt_versions WHERE prompt_id = ? ORDER BY version_no ASC`, promptID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VersionSummary{}
	for rows.Next() {
		var v VersionSummary
		if rows.Scan(&v.VersionNo, &v.CreatedAt, &v.Title, &v.ChangeNote) == nil {
			out = append(out, v)
		}
	}
	return out, nil
}

type versionRow struct {
	versionNo                              int
	title, userPrompt, systemPrompt, notes string
	createdAt                              string
}

func (a *App) selectVersion(promptID int64, versionNo int) (*versionRow, error) {
	var v versionRow
	err := a.db.QueryRow(`SELECT version_no, title, user_prompt, system_prompt, notes, created_at
		FROM prompt_versions WHERE prompt_id = ? AND version_no = ?`, promptID, versionNo).
		Scan(&v.versionNo, &v.title, &v.userPrompt, &v.systemPrompt, &v.notes, &v.createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func snapshotText(v *versionRow) string {
	trim := func(s string) string { return strings.TrimRight(s, " \t\r\n") }
	return fmt.Sprintf("[title]\n%s\n[user_prompt]\n%s\n[notes]\n%s\n",
		trim(v.title), trim(v.userPrompt), trim(v.notes))
}

func (a *App) diffVersions(promptID int64, from, to int) (string, error) {
	if p, _ := a.getPrompt(promptID); p == nil {
		return "", notFound()
	}
	before, err := a.selectVersion(promptID, from)
	if err != nil {
		return "", err
	}
	after, err := a.selectVersion(promptID, to)
	if err != nil {
		return "", err
	}
	if before == nil || after == nil {
		return "", invalidBody(map[string]any{"path": "from/to", "message": fmt.Sprintf("版本越界：from=%d to=%d", from, to)})
	}
	return difflib.GetUnifiedDiffString(difflib.UnifiedDiff{
		A:        difflib.SplitLines(snapshotText(before)),
		B:        difflib.SplitLines(snapshotText(after)),
		FromFile: fmt.Sprintf("v%d", from),
		ToFile:   fmt.Sprintf("v%d", to),
		Context:  3,
	})
}

func (a *App) rollbackToVersion(promptID int64, versionNo int) (Prompt, error) {
	tx, err := a.db.Begin()
	if err != nil {
		return Prompt{}, err
	}
	defer func() { _ = tx.Rollback() }()
	cur, err := scanPrompt(tx.QueryRow(`SELECT `+promptColumns+` FROM prompts p WHERE p.id = ?`, promptID))
	if errors.Is(err, sql.ErrNoRows) {
		return Prompt{}, notFound()
	}
	if err != nil {
		return Prompt{}, err
	}
	var snap versionRow
	err = tx.QueryRow(`SELECT version_no, title, user_prompt, system_prompt, notes, created_at
		FROM prompt_versions WHERE prompt_id = ? AND version_no = ?`, promptID, versionNo).
		Scan(&snap.versionNo, &snap.title, &snap.userPrompt, &snap.systemPrompt, &snap.notes, &snap.createdAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Prompt{}, notFound()
	}
	if err != nil {
		return Prompt{}, err
	}
	// FR-129: rollback only creates a new version when the restored content really differs.
	if cur.Title == snap.title && cur.UserPrompt == snap.userPrompt && cur.Notes == snap.notes {
		_ = tx.Rollback()
		p, err := a.getPrompt(promptID)
		if err != nil || p == nil {
			return Prompt{}, notFound()
		}
		return *p, nil
	}
	next := cur.VersionNo + 1
	now := nowIso()
	if _, err := tx.Exec(`UPDATE prompts SET title=?, user_prompt=?, system_prompt='', notes=?, version_no=?, updated_at=? WHERE id=?`,
		snap.title, snap.userPrompt, snap.notes, next, now, promptID); err != nil {
		return Prompt{}, err
	}
	if _, err := tx.Exec(`INSERT INTO prompt_versions (prompt_id, version_no, title, user_prompt, system_prompt, notes, change_note, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, promptID, next, snap.title, snap.userPrompt, snap.systemPrompt, snap.notes, fmt.Sprintf("回滚到 v%d", versionNo), now); err != nil {
		return Prompt{}, err
	}
	if err := pruneVersions(tx, promptID); err != nil {
		return Prompt{}, err
	}
	if err := tx.Commit(); err != nil {
		return Prompt{}, err
	}
	p, err := a.getPrompt(promptID)
	if err != nil || p == nil {
		return Prompt{}, notFound()
	}
	return *p, nil
}
