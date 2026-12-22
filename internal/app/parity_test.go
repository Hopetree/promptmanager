package app

import (
	"database/sql"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestVariableSyntaxDefaultsEscapesAndCRLF(t *testing.T) {
	text := `A={{name|default("first\nsecond")}} B={{ x }} C=\{{escaped}} D={{ y | default(' z ') }} E={{empty|default("d")}} F={{x|upper}} G={{no | default()}}`
	scan := scanVariables(text)
	wantVars := []string{"name", "x", "y", "empty", "no"}
	if fmt.Sprint(scan.Variables) != fmt.Sprint(wantVars) {
		t.Fatalf("variables = %v, want %v", scan.Variables, wantVars)
	}
	if scan.Defaults["name"] != "first\nsecond" {
		t.Fatalf("multi-line default = %q", scan.Defaults["name"])
	}
	if scan.Defaults["y"] != " z " {
		t.Fatalf("quoted default should preserve inner whitespace: %q", scan.Defaults["y"])
	}
	if v, ok := scan.Defaults["no"]; !ok || v != "" {
		t.Fatalf("default() should be empty string, got %q ok=%v", v, ok)
	}
	if _, ok := scan.Defaults["x"]; ok {
		t.Fatal("invalid filter x|upper must not get a default")
	}

	rendered, missing := renderVariables(text, map[string]any{
		"x":     "line1\r\nline2\rline3",
		"empty": "",
	}, scan.Defaults)
	for _, want := range []string{
		`A=first` + "\n" + `second`,
		"B=line1\nline2\nline3",
		`C={{escaped}}`,
		`D= z `,
		`E=`,
		`F={{x|upper}}`,
		`G=`,
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("rendered missing %q:\n%s", want, rendered)
		}
	}
	if fmt.Sprint(missing) != "[]" {
		t.Fatalf("missing should be empty (defaults + values cover all named vars), got %v", missing)
	}
}

func TestRememberVariablesVersionRulesAndRollback(t *testing.T) {
	a := newTestApp(t)
	cookie := a.testSession(t)
	srv := httptest.NewServer(a)
	defer srv.Close()

	created := map[string]any{}
	code, _, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/prompts", cookie, "", map[string]any{
		"title": "v1", "user_prompt": "hello {{name}}", "remember_variables": false, "change_note": "首版",
	})
	if code != 201 {
		t.Fatalf("create: %d %s", code, raw)
	}
	code, created, raw = apiJSON(t, srv.Config.Handler, "GET", "/api/prompts/1", cookie, "", nil)
	if code != 200 {
		t.Fatalf("get: %d %s", code, raw)
	}
	if created["remember_variables"] != false || int(created["version_no"].(float64)) != 1 {
		t.Fatalf("created prompt: %s", raw)
	}
	updatedAt := created["updated_at"].(string)

	// Metadata-only updates must not create versions or touch updated_at.
	for _, body := range []map[string]any{
		{"favorite": true},
		{"remember_variables": true},
		{"tags": []string{"a", "b"}},
	} {
		code, got, raw := apiJSON(t, srv.Config.Handler, "PUT", "/api/prompts/1", cookie, "", body)
		if code != 200 {
			t.Fatalf("metadata update %v: %d %s", body, code, raw)
		}
		if int(got["version_no"].(float64)) != 1 || got["updated_at"].(string) != updatedAt {
			t.Fatalf("metadata update %v changed version/updated_at: %s", body, raw)
		}
	}
	_, versions, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/prompts/1/versions", cookie, "", nil)
	if len(versions["items"].([]any)) != 1 {
		t.Fatalf("versions after metadata updates = %s", raw)
	}

	// Content change creates v2 + change note.
	code, v2, raw := apiJSON(t, srv.Config.Handler, "PUT", "/api/prompts/1", cookie, "", map[string]any{
		"notes": "补充", "change_note": "改备注",
	})
	if code != 200 || int(v2["version_no"].(float64)) != 2 {
		t.Fatalf("content update: %d %s", code, raw)
	}
	_, versions, _ = apiJSON(t, srv.Config.Handler, "GET", "/api/prompts/1/versions", cookie, "", nil)
	items := versions["items"].([]any)
	latest := items[len(items)-1].(map[string]any)
	if latest["change_note"] != "改备注" {
		t.Fatalf("change_note not persisted: %v", latest)
	}

	// Rollback to v1 creates v3 (content differs).
	code, v3, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/prompts/1/versions/1/rollback", cookie, "", nil)
	if code != 200 || int(v3["version_no"].(float64)) != 3 || v3["notes"] != "" {
		t.Fatalf("rollback v1: %d %s", code, raw)
	}
	// Rollback to current content v3 is a no-op (no new version).
	code, same, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/prompts/1/versions/3/rollback", cookie, "", nil)
	if code != 200 || int(same["version_no"].(float64)) != 3 {
		t.Fatalf("no-op rollback: %d %s", code, raw)
	}
	_, versions, _ = apiJSON(t, srv.Config.Handler, "GET", "/api/prompts/1/versions", cookie, "", nil)
	if len(versions["items"].([]any)) != 3 {
		t.Fatalf("no-op rollback created version: %v", versions)
	}
}

func TestExportImportPreservesRememberSortAndValidates(t *testing.T) {
	a := newTestApp(t)
	cookie := a.testSession(t)
	srv := httptest.NewServer(a)
	defer srv.Close()

	_, p1, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/prompts", cookie, "", map[string]any{"title": "one", "user_prompt": "p1", "remember_variables": false})
	if p1 == nil {
		t.Fatalf("create p1: %s", raw)
	}
	_, p2, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/prompts", cookie, "", map[string]any{"title": "two", "user_prompt": "p2", "remember_variables": true})
	if p2 == nil {
		t.Fatalf("create p2: %s", raw)
	}
	id1 := int64(p1["id"].(float64))
	id2 := int64(p2["id"].(float64))
	// Set custom order [id2, id1].
	code, _, raw := apiJSON(t, srv.Config.Handler, "PATCH", "/api/prompts/order", cookie, "", map[string]any{"ids": []int64{id2, id1}})
	if code != 204 {
		t.Fatalf("reorder: %d %s", code, raw)
	}
	code, exported, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/export", cookie, "", nil)
	if code != 200 || exported["app"] != "promptmanager" {
		t.Fatalf("export failed: %d %s", code, raw)
	}
	exportedPrompts := exported["prompts"].([]any)
	if len(exportedPrompts) != 2 {
		t.Fatalf("export prompts: %s", raw)
	}
	var first map[string]any
	for _, item := range exportedPrompts {
		p := item.(map[string]any)
		if int64(p["id"].(float64)) == id1 {
			first = p
		}
	}
	if first == nil {
		t.Fatalf("id1 missing in export: %s", raw)
	}
	if first["remember_variables"] != false {
		t.Fatalf("export remember_variables lost: %v", first)
	}
	sortOrders := map[int64]int{}
	for _, item := range exportedPrompts {
		p := item.(map[string]any)
		sortOrders[int64(p["id"].(float64))] = int(p["sort_order"].(float64))
	}
	if sortOrders[id2] >= sortOrders[id1] {
		t.Fatalf("export sort_order not preserved: %v", sortOrders)
	}

	// Replace import roundtrip keeps fields and custom order.
	code, _, raw = apiJSON(t, srv.Config.Handler, "POST", "/api/import", cookie, "", map[string]any{"mode": "replace", "data": exported})
	if code != 200 {
		t.Fatalf("replace import: %d %s", code, raw)
	}
	_, got, raw := apiJSON(t, srv.Config.Handler, "GET", fmt.Sprintf("/api/prompts/%d", id1), cookie, "", nil)
	if got["remember_variables"] != false || got["title"] != "one" {
		t.Fatalf("import lost remember_variables/content: %s", raw)
	}
	_, list, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/prompts?sort=custom", cookie, "", nil)
	items := list["items"].([]any)
	if len(items) != 2 || int64(items[0].(map[string]any)["id"].(float64)) != id2 {
		t.Fatalf("custom order lost after import: %s", raw)
	}

	// Invalid import: duplicate version_no must be rejected before writing.
	bad := map[string]any{
		"app": "promptmanager", "schema_version": 1,
		"folders": []any{}, "tags": []any{},
		"prompts": []any{map[string]any{
			"id": 99, "title": "bad", "user_prompt": "x",
			"versions": []any{
				map[string]any{"version_no": 1, "title": "bad", "user_prompt": "x", "notes": ""},
				map[string]any{"version_no": 1, "title": "bad", "user_prompt": "x", "notes": ""},
			},
		}},
	}
	code, errResp, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/import", cookie, "", map[string]any{"mode": "replace", "data": bad})
	if code != 400 || errResp["error"] != "invalid_import" {
		t.Fatalf("duplicate version import should be 400 invalid_import: %d %s", code, raw)
	}
	_, list, _ = apiJSON(t, srv.Config.Handler, "GET", "/api/prompts", cookie, "", nil)
	if len(list["items"].([]any)) != 2 {
		t.Fatalf("failed import changed data: %v", list)
	}
}

func TestFolderCountsIncludeAndHeaders(t *testing.T) {
	a := newTestApp(t)
	cookie := a.testSession(t)
	srv := httptest.NewServer(a)
	defer srv.Close()

	_, root, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/folders", cookie, "", map[string]any{"name": "root", "parent_id": nil})
	if root == nil {
		t.Fatalf("create root: %s", raw)
	}
	rootID := int64(root["id"].(float64))
	_, child, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/folders", cookie, "", map[string]any{"name": "child", "parent_id": rootID})
	if child == nil {
		t.Fatalf("create child: %s", raw)
	}
	childID := int64(child["id"].(float64))
	apiJSON(t, srv.Config.Handler, "POST", "/api/prompts", cookie, "", map[string]any{"title": "in child", "user_prompt": "a", "folder_id": childID})
	apiJSON(t, srv.Config.Handler, "POST", "/api/prompts", cookie, "", map[string]any{"title": "in root", "user_prompt": "b", "folder_id": rootID})
	apiJSON(t, srv.Config.Handler, "POST", "/api/prompts", cookie, "", map[string]any{"title": "none", "user_prompt": "c"})

	code, list, raw := apiJSON(t, srv.Config.Handler, "GET", "/api/prompts?include=folder_counts", cookie, "", nil)
	if code != 200 {
		t.Fatalf("list include: %d %s", code, raw)
	}
	counts, ok := list["folder_counts"].(map[string]any)
	if !ok {
		t.Fatalf("folder_counts missing: %s", raw)
	}
	if int(counts[fmt.Sprint(rootID)].(float64)) != 2 || int(counts[fmt.Sprint(childID)].(float64)) != 1 {
		t.Fatalf("folder_counts wrong: %s", raw)
	}
	_, filtered, _ := apiJSON(t, srv.Config.Handler, "GET", fmt.Sprintf("/api/prompts?folder_id=%d", rootID), cookie, "", nil)
	if int(filtered["total"].(float64)) != 2 {
		t.Fatalf("folder filter total != folder_counts[root]: %v", filtered)
	}
	_, plain, _ := apiJSON(t, srv.Config.Handler, "GET", "/api/prompts", cookie, "", nil)
	if _, exists := plain["folder_counts"]; exists {
		t.Fatalf("folder_counts should be absent without include: %v", plain)
	}
	code, _, _ = apiJSON(t, srv.Config.Handler, "GET", "/api/prompts?include=nope", cookie, "", nil)
	if code != 400 {
		t.Fatalf("invalid include = %d, want 400", code)
	}

	// API responses must be no-store and carry the security headers.
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/prompts", nil)
	srv.Config.Handler.ServeHTTP(rec, req)
	if rec.Code != 401 {
		t.Fatalf("unauthenticated /api/prompts = %d", rec.Code)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("missing Cache-Control no-store: %q", rec.Header().Get("Cache-Control"))
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("security headers missing: %v", rec.Header())
	}
}

func TestConfigPublicOriginAndDBPermissions(t *testing.T) {
	t.Setenv("PUBLIC_ORIGIN", "http://example.com")
	if _, err := LoadConfig(); err == nil {
		t.Fatal("PUBLIC_ORIGIN http:// should be rejected")
	}
	t.Setenv("PUBLIC_ORIGIN", "https://example.com")
	if cfg, err := LoadConfig(); err != nil || cfg.PublicOrigin != "https://example.com" {
		t.Fatalf("PUBLIC_ORIGIN https should be accepted: cfg=%+v err=%v", cfg, err)
	}

	dir := t.TempDir()
	a, err := New(Config{DataDir: dir, Version: Version})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"pm.db", "pm.db-wal", "pm.db-shm"} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatalf("stat %s: %v", name, err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode = %o, want 600", name, info.Mode().Perm())
		}
	}
	_ = a.Close()
}

func TestMigrationChecksumTamperDetection(t *testing.T) {
	check := func(name string, wantSub string, mutate func(*sql.DB)) {
		t.Helper()
		dir := t.TempDir()
		db := seedMigrationsUpTo(t, dir, 18)
		mutate(db)
		_ = db.Close()
		if _, err := New(Config{DataDir: dir, Version: Version}); err == nil {
			t.Fatalf("%s: New should fail", name)
		} else if !strings.Contains(err.Error(), wantSub) {
			t.Fatalf("%s: unexpected error: %v", name, err)
		}
	}
	check("checksum", "被改动过", func(db *sql.DB) {
		_, _ = db.Exec(`UPDATE schema_migrations SET checksum = 'tampered' WHERE version = 1`)
	})
	check("filename", "文件名与记录不符", func(db *sql.DB) {
		_, _ = db.Exec(`UPDATE schema_migrations SET name = '001_renamed.sql' WHERE version = 1`)
	})
	check("deleted", "文件不见了", func(db *sql.DB) {
		_, _ = db.Exec(`INSERT INTO schema_migrations (version, name, applied_at, checksum) VALUES (0, '000_missing.sql', '2026-01-01T00:00:00.000Z', NULL)`)
	})
}

func TestNode19DatabaseDataPreservedAfterMigration(t *testing.T) {
	dir := t.TempDir()
	db := seedMigrationsUpTo(t, dir, 10)
	stmts := []string{
		`INSERT INTO folders (id, name, parent_id, sort_order, created_at, updated_at) VALUES (1, 'root', NULL, 5, '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`,
		`INSERT INTO tags (id, name, created_at, updated_at) VALUES (1, 'tag-a', '2026-01-01T00:00:00.000Z', '2026-01-01T00:00:00.000Z')`,
		`INSERT INTO prompts (id, title, user_prompt, system_prompt, notes, folder_id, favorite, remember_variables, version_no, sort_order, created_at, updated_at)
		 VALUES (1, 'legacy', 'hello {{x|default("y")}}', 'legacy sys', 'notes', 1, 1, 0, 1, 7, '2026-01-01T00:00:00.000Z', '2026-01-02T00:00:00.000Z')`,
		`INSERT INTO prompt_versions (prompt_id, version_no, title, user_prompt, system_prompt, notes, created_at)
		 VALUES (1, 1, 'legacy', 'hello {{x|default("y")}}', 'legacy sys', 'notes', '2026-01-01T00:00:00.000Z')`,
		`INSERT INTO prompt_tags (prompt_id, tag_id) VALUES (1, 1)`,
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("seed raw data: %v", err)
		}
	}
	_ = db.Close()
	a, err := New(Config{DataDir: dir, Version: Version})
	if err != nil {
		t.Fatalf("migrate node v1.9 data: %v", err)
	}
	defer a.Close()
	p, err := a.getPrompt(1)
	if err != nil || p == nil {
		t.Fatalf("prompt lost: %v", err)
	}
	if p.RememberVariables || !p.Favorite || p.FolderID == nil || *p.FolderID != 1 || len(p.Tags) != 1 || p.Tags[0] != "tag-a" {
		t.Fatalf("prompt fields lost after migration: %+v", *p)
	}
	var promptSort int
	if err := a.db.QueryRow(`SELECT sort_order FROM prompts WHERE id = 1`).Scan(&promptSort); err != nil || promptSort != 7 {
		t.Fatalf("prompt sort_order lost: %d err=%v", promptSort, err)
	}
	if p.VersionNo != 1 || p.Title != "legacy" {
		t.Fatalf("prompt content/version lost: %+v", *p)
	}
	versions, err := a.listVersions(1)
	if err != nil || len(versions) != 1 || versions[0].ChangeNote != "初始版本" {
		t.Fatalf("legacy versions/change_note: %+v err=%v", versions, err)
	}
	exported, err := a.buildExport()
	if err != nil || len(exported.Prompts) != 1 || exported.Prompts[0].RememberVariables || exported.Prompts[0].SortOrder != 7 {
		t.Fatalf("export lost fields: %+v err=%v", exported, err)
	}
}

func TestVariablesAPIAndRenderDefaults(t *testing.T) {
	a := newTestApp(t)
	cookie := a.testSession(t)
	srv := httptest.NewServer(a)
	defer srv.Close()
	code, p, raw := apiJSON(t, srv.Config.Handler, "POST", "/api/prompts", cookie, "", map[string]any{
		"title": "vars", "user_prompt": `Hi {{name}} / {{ code | default("a\nb") }} / {{fallback | default("d")}}`,
	})
	if code != 201 {
		t.Fatalf("create vars prompt: %d %s", code, raw)
	}
	id := int64(p["id"].(float64))
	code, vars, raw := apiJSON(t, srv.Config.Handler, "GET", fmt.Sprintf("/api/prompts/%d/variables", id), cookie, "", nil)
	if code != 200 {
		t.Fatalf("variables: %d %s", code, raw)
	}
	defaults := vars["defaults"].(map[string]any)
	if defaults["code"] != "a\nb" || defaults["fallback"] != "d" {
		t.Fatalf("variables defaults: %s", raw)
	}
	code, rendered, raw := apiJSON(t, srv.Config.Handler, "POST", fmt.Sprintf("/api/prompts/%d/render", id), cookie, "", map[string]any{
		"values": map[string]any{"name": "X\r\nY"},
	})
	if code != 200 {
		t.Fatalf("render: %d %s", code, raw)
	}
	want := "Hi X\nY / a\nb / d"
	if rendered["user_prompt"] != want {
		t.Fatalf("render = %q want %q", rendered["user_prompt"], want)
	}
	if len(rendered["missing"].([]any)) != 0 {
		t.Fatalf("missing should be empty: %s", raw)
	}
}

func TestAssistantDefaultsExplainVariableDefaultSyntax(t *testing.T) {
	a := newTestApp(t)
	settings := a.getAssistantSettings()
	if settings.SystemPrompt != defaultAssistantSystemPrompt {
		t.Fatal("fresh DB system prompt should equal updated default constant")
	}
	if settings.BoundPromptTemplate != defaultBoundPromptTemplate {
		t.Fatal("fresh DB bound prompt should equal updated default constant")
	}
	for label, text := range map[string]string{"system": settings.SystemPrompt, "bound": settings.BoundPromptTemplate} {
		wants := []string{"{{变量名 | default(默认值)}}", "\\|", "\\n", "变量名内部绝对不能包含空格", "{{目标_技能}}"}
		if label == "system" {
			wants = append(wants, "default()", "prompt_get", "prompt_render")
		} else {
			wants = append(wants, "prompt_get", "defaults")
		}
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Fatalf("%s prompt missing %q: %s", label, want, text)
			}
		}
	}
	byName := map[string]Tool{}
	for _, tool := range a.tools() {
		byName[tool.Name] = tool
	}
	for _, name := range []string{"prompt_get", "prompt_render", "prompt_create", "prompt_update"} {
		if !strings.Contains(byName[name].Description, "default(") && !strings.Contains(byName[name].Description, "defaults") {
			t.Fatalf("%s description missing variable default guidance: %s", name, byName[name].Description)
		}
	}
	if !strings.Contains(fmt.Sprint(byName["prompt_render"].Description), "未提供") || !strings.Contains(byName["prompt_get"].Description, "defaults") {
		t.Fatalf("tool descriptions incomplete: %+v", byName)
	}
}

func TestMigration019UpdatesDefaultsAndPreservesCustom(t *testing.T) {
	// Default old DB (schema 18) gets the new guidance from migration 019.
	dir := t.TempDir()
	db := seedMigrationsUpTo(t, dir, 18)
	var old string
	if err := db.QueryRow(`SELECT system_prompt FROM ai_assistant_settings WHERE id = 1`).Scan(&old); err != nil {
		t.Fatalf("read old default: %v", err)
	}
	if strings.Contains(old, "{{变量名 | default(默认值)}}") {
		t.Fatal("pre-019 seed unexpectedly already has default syntax guidance")
	}
	_ = db.Close()
	a, err := New(Config{DataDir: dir, Version: Version})
	if err != nil {
		t.Fatalf("migrate 019: %v", err)
	}
	if a.schemaV != 24 {
		t.Fatalf("schemaV = %d, want 24", a.schemaV)
	}
	settings := a.getAssistantSettings()
	if settings.SystemPrompt != defaultAssistantSystemPrompt || settings.BoundPromptTemplate != defaultBoundPromptTemplate {
		t.Fatalf("migration 019 did not align defaults with constants: %+v", settings)
	}
	_ = a.Close()

	// Customized admin prompts without legacy markers must not be overwritten.
	dir2 := t.TempDir()
	db2 := seedMigrationsUpTo(t, dir2, 18)
	if _, err := db2.Exec(`UPDATE ai_assistant_settings SET system_prompt = 'CUSTOM SYS', bound_prompt_template = 'CUSTOM BOUND' WHERE id = 1`); err != nil {
		t.Fatal(err)
	}
	_ = db2.Close()
	a2, err := New(Config{DataDir: dir2, Version: Version})
	if err != nil {
		t.Fatalf("migrate custom DB: %v", err)
	}
	defer a2.Close()
	custom := a2.getAssistantSettings()
	if custom.SystemPrompt != "CUSTOM SYS" || custom.BoundPromptTemplate != "CUSTOM BOUND" {
		t.Fatalf("migration 019 overwrote custom prompts: %+v", custom)
	}
}
