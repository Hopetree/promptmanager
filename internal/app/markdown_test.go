package app

import (
	"strings"
	"testing"
)

func TestRenderMarkdownFormatsAndSanitizes(t *testing.T) {
	input := "# 标题\n\n- **加粗**\n- `行内代码`\n\n```go\npackage main\nfmt.Println(\"<tag>\")\n```\n\n<script>alert(1)</script>\n\n[危险](javascript:alert(1))"
	got := renderMarkdown(input)
	for _, want := range []string{"<h1>标题</h1>", "<strong>加粗</strong>", "<code>行内代码</code>", `class="hljs language-go"`, "hljs-keyword", "hljs-title", "Println", "&lt;tag&gt;"} {
		if !strings.Contains(got, want) {
			t.Fatalf("rendered html missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "<script") || strings.Contains(got, "javascript:") {
		t.Fatalf("dangerous html survived sanitization:\n%s", got)
	}
	varHighlight := renderMarkdown("你好 {{name}} 与 {{tone | default(专业)}}，`{{inline}}`\n\n```\n{{in_code}}\n```")
	if !strings.Contains(varHighlight, `<span class="pm-var">{{name}}</span>`) {
		t.Fatalf("template variable not highlighted:\n%s", varHighlight)
	}
	if strings.Contains(varHighlight, `<span class="pm-var">{{in_code}}</span>`) || strings.Contains(varHighlight, `<span class="pm-var">{{inline}}</span>`) {
		t.Fatalf("template variable highlighted inside code:\n%s", varHighlight)
	}
}

func BenchmarkRenderMarkdownSmall(b *testing.B) {
	input := "## 任务\n\n请审查以下 {{language}} 代码：\n\n- 关注 **安全** 与 `边界条件`\n- 输出结论\n\n```python\nprint('hello')\n```"
	b.ReportAllocs()
	b.SetBytes(int64(len(input)))
	for i := 0; i < b.N; i++ {
		if renderMarkdown(input) == "" {
			b.Fatal("empty output")
		}
	}
}

func BenchmarkRenderMarkdownPrompt(b *testing.B) {
	// A realistic long prompt (~30 KB: headings, lists, code blocks, constraints).
	block := "## 输出要求\n\n1. 先给结论，再给证据与修改建议。\n2. 每个问题标注严重级别和位置。\n3. 不编造上下文。\n\n```text\n示例代码片段\n```\n\n"
	input := strings.Repeat(block, 80)
	b.ReportAllocs()
	b.SetBytes(int64(len(input)))
	for i := 0; i < b.N; i++ {
		if renderMarkdown(input) == "" {
			b.Fatal("empty output")
		}
	}
}
