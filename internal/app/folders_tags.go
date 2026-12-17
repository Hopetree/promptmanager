package app

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

type FolderInput struct {
	NameSet      bool
	Name         string
	ParentIDSet  bool
	ParentID     *int64
	SortOrderSet bool
	SortOrder    int
}

func requireFolderName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", invalidBody(map[string]any{"path": "name", "message": "文件夹名不能为空"})
	}
	if utf8.RuneCountInString(name) > 200 {
		return "", invalidBody(map[string]any{"path": "name", "message": "文件夹名不能超过 200 个字符"})
	}
	return name, nil
}

func requireTagName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", invalidBody(map[string]any{"path": "name", "message": "标签名不能为空"})
	}
	if utf8.RuneCountInString(name) > 64 {
		return "", invalidBody(map[string]any{"path": "name", "message": "标签名不能超过 64 个字符"})
	}
	return name, nil
}

func (a *App) listFolders() ([]Folder, error) {
	rows, err := a.db.Query(`SELECT id, name, parent_id, sort_order FROM folders ORDER BY sort_order ASC, id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Folder{}
	for rows.Next() {
		var f Folder
		var parent sql.NullInt64
		if err := rows.Scan(&f.ID, &f.Name, &parent, &f.SortOrder); err != nil {
			return nil, err
		}
		f.ParentID = nullInt(parent)
		out = append(out, f)
	}
	return out, nil
}

func (a *App) folderByID(id int64) (*Folder, error) {
	var f Folder
	var parent sql.NullInt64
	err := a.db.QueryRow(`SELECT id, name, parent_id, sort_order FROM folders WHERE id = ?`, id).
		Scan(&f.ID, &f.Name, &parent, &f.SortOrder)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f.ParentID = nullInt(parent)
	return &f, nil
}

func (a *App) createFolder(in FolderInput) (Folder, error) {
	name, err := requireFolderName(in.Name)
	if err != nil {
		return Folder{}, err
	}
	parent := in.ParentID
	if parent != nil && !a.folderExists(*parent) {
		return Folder{}, invalidBody(map[string]any{"path": "parent_id", "message": fmt.Sprintf("父文件夹 %d 不存在", *parent)})
	}
	now := nowIso()
	sortOrder := 0
	if in.SortOrderSet {
		sortOrder = in.SortOrder
	}
	res, err := a.db.Exec(`INSERT INTO folders (name, parent_id, sort_order, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		name, parent, sortOrder, now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Folder{}, invalidBody(map[string]any{"path": "name", "message": "同一父文件夹下已存在同名文件夹"})
		}
		return Folder{}, err
	}
	id, _ := res.LastInsertId()
	return Folder{ID: id, Name: name, ParentID: parent, SortOrder: sortOrder}, nil
}

// countPromptsByFolder mirrors FR-141: one recursive query returns each folder's
// inclusive count (its own prompts + all descendant folders), matching the folder_id filter.
func (a *App) countPromptsByFolder() (map[int64]int, error) {
	rows, err := a.db.Query(`WITH RECURSIVE sub(root_id, id) AS (
		SELECT id, id FROM folders
		UNION ALL
		SELECT sub.root_id, f.id FROM folders f JOIN sub ON f.parent_id = sub.id
	)
	SELECT sub.root_id, COUNT(p.id) FROM sub
	LEFT JOIN prompts p ON p.folder_id = sub.id
	GROUP BY sub.root_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var count int
		if err := rows.Scan(&id, &count); err != nil {
			return nil, err
		}
		out[id] = count
	}
	return out, rows.Err()
}

func (a *App) isDescendantFolder(ancestorID, candidateID int64) bool {
	seen := map[int64]bool{}
	cur := candidateID
	for {
		if cur == ancestorID {
			return true
		}
		if seen[cur] {
			return true
		}
		seen[cur] = true
		f, err := a.folderByID(cur)
		if err != nil || f == nil || f.ParentID == nil {
			return false
		}
		cur = *f.ParentID
	}
}

func (a *App) updateFolder(id int64, in FolderInput) (Folder, error) {
	cur, err := a.folderByID(id)
	if err != nil {
		return Folder{}, err
	}
	if cur == nil {
		return Folder{}, notFound()
	}
	name := cur.Name
	if in.NameSet {
		name, err = requireFolderName(in.Name)
		if err != nil {
			return Folder{}, err
		}
	}
	parent := cur.ParentID
	if in.ParentIDSet {
		parent = in.ParentID
	}
	if parent != nil {
		if *parent == id {
			return Folder{}, invalidBody(map[string]any{"path": "parent_id", "message": "不能把文件夹挂到自己下面"})
		}
		if !a.folderExists(*parent) {
			return Folder{}, invalidBody(map[string]any{"path": "parent_id", "message": fmt.Sprintf("父文件夹 %d 不存在", *parent)})
		}
		if a.isDescendantFolder(id, *parent) {
			return Folder{}, invalidBody(map[string]any{"path": "parent_id", "message": "不能把文件夹挂到自己的后代下面（会成环）"})
		}
	}
	sortOrder := cur.SortOrder
	if in.SortOrderSet {
		sortOrder = in.SortOrder
	}
	_, err = a.db.Exec(`UPDATE folders SET name=?, parent_id=?, sort_order=?, updated_at=? WHERE id=?`,
		name, parent, sortOrder, nowIso(), id)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Folder{}, invalidBody(map[string]any{"path": "name", "message": "同一父文件夹下已存在同名文件夹"})
		}
		return Folder{}, err
	}
	return Folder{ID: id, Name: name, ParentID: parent, SortOrder: sortOrder}, nil
}

func (a *App) deleteFolder(id int64) error {
	f, err := a.folderByID(id)
	if err != nil {
		return err
	}
	if f == nil {
		return notFound()
	}
	var count int
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM folders WHERE parent_id = ?`, id).Scan(&count)
	if count > 0 {
		return conflict("folder_not_empty", "")
	}
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM prompts WHERE folder_id = ?`, id).Scan(&count)
	if count > 0 {
		return conflict("folder_not_empty", "")
	}
	_, err = a.db.Exec(`DELETE FROM folders WHERE id = ?`, id)
	return err
}

func (a *App) reorderFolders(parentID *int64, ids []int64) error {
	if err := validateIDs(ids); err != nil {
		return err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range ids {
		var actualParent sql.NullInt64
		err := tx.QueryRow(`SELECT parent_id FROM folders WHERE id = ?`, id).Scan(&actualParent)
		if errors.Is(err, sql.ErrNoRows) {
			return invalidBody(map[string]any{"path": "ids", "message": fmt.Sprintf("以下 folder id 不存在：%d", id)})
		}
		if err != nil {
			return err
		}
		match := (actualParent.Valid == false && parentID == nil) || (actualParent.Valid && parentID != nil && actualParent.Int64 == *parentID)
		if !match {
			return invalidBody(map[string]any{"path": "ids", "message": fmt.Sprintf("以下文件夹不属于 parent_id=%v（本期不支持跨父级移动）：%d", parentID, id)})
		}
		if _, err := tx.Exec(`UPDATE folders SET sort_order = ? WHERE id = ?`, i+1, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ---- tags ----

func (a *App) listTags() ([]Tag, error) {
	rows, err := a.db.Query(`SELECT t.id, t.name, COUNT(pt.prompt_id) AS c FROM tags t
		LEFT JOIN prompt_tags pt ON pt.tag_id = t.id GROUP BY t.id, t.name ORDER BY t.name ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Tag{}
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Name, &t.Count); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

func (a *App) tagCount(id int64) int {
	var n int
	_ = a.db.QueryRow(`SELECT COUNT(*) FROM prompt_tags WHERE tag_id = ?`, id).Scan(&n)
	return n
}

func (a *App) createTag(rawName string) (Tag, error) {
	name, err := requireTagName(rawName)
	if err != nil {
		return Tag{}, err
	}
	var existing int64
	if err := a.db.QueryRow(`SELECT id FROM tags WHERE name = ?`, name).Scan(&existing); err == nil {
		return Tag{}, invalidBody(map[string]any{"path": "name", "message": fmt.Sprintf("标签「%s」已存在", name)})
	}
	now := nowIso()
	res, err := a.db.Exec(`INSERT INTO tags (name, created_at, updated_at) VALUES (?, ?, ?)`, name, now, now)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Tag{}, invalidBody(map[string]any{"path": "name", "message": "标签名已存在"})
		}
		return Tag{}, err
	}
	id, _ := res.LastInsertId()
	return Tag{ID: id, Name: name, Count: 0}, nil
}

func (a *App) renameTag(id int64, rawName string) (Tag, error) {
	name, err := requireTagName(rawName)
	if err != nil {
		return Tag{}, err
	}
	var sourceName string
	if err := a.db.QueryRow(`SELECT name FROM tags WHERE id = ?`, id).Scan(&sourceName); errors.Is(err, sql.ErrNoRows) {
		return Tag{}, notFound()
	} else if err != nil {
		return Tag{}, err
	}
	if sourceName == name {
		return Tag{ID: id, Name: sourceName, Count: a.tagCount(id)}, nil
	}
	var targetID int64
	err = a.db.QueryRow(`SELECT id FROM tags WHERE name = ?`, name).Scan(&targetID)
	if errors.Is(err, sql.ErrNoRows) {
		if _, err := a.db.Exec(`UPDATE tags SET name = ?, updated_at = ? WHERE id = ?`, name, nowIso(), id); err != nil {
			return Tag{}, err
		}
		return Tag{ID: id, Name: name, Count: a.tagCount(id)}, nil
	}
	if err != nil {
		return Tag{}, err
	}
	tx, err := a.db.Begin()
	if err != nil {
		return Tag{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.Exec(`INSERT OR IGNORE INTO prompt_tags (prompt_id, tag_id) SELECT prompt_id, ? FROM prompt_tags WHERE tag_id = ?`, targetID, id); err != nil {
		return Tag{}, err
	}
	if _, err := tx.Exec(`DELETE FROM prompt_tags WHERE tag_id = ?`, id); err != nil {
		return Tag{}, err
	}
	if _, err := tx.Exec(`DELETE FROM tags WHERE id = ?`, id); err != nil {
		return Tag{}, err
	}
	if err := tx.Commit(); err != nil {
		return Tag{}, err
	}
	return Tag{ID: targetID, Name: name, Count: a.tagCount(targetID)}, nil
}

func (a *App) deleteTag(id int64) error {
	res, err := a.db.Exec(`DELETE FROM tags WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return notFound()
	}
	return nil
}
