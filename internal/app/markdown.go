package app

import (
	"bytes"
	"html"
	"regexp"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extensionast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/renderer"
	rendererhtml "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/util"
)

// Syntax highlighting mirrors the original highlight.js pipeline: fenced/indented code
// blocks are tokenized with Chroma and emitted with hljs-* class names consumed by
// web/src/styles/markdown.css (colors follow the app theme via --pm-code-* variables).
const maxAutoDetectLength = 20_000

var safeLanguageRe = regexp.MustCompile(`[^A-Za-z0-9_+#.-]+`)

type codeHighlightRenderer struct{}

func (r *codeHighlightRenderer) RegisterFuncs(reg renderer.NodeRendererFuncRegisterer) {
	reg.Register(ast.KindFencedCodeBlock, r.renderFencedCodeBlock)
	reg.Register(ast.KindCodeBlock, r.renderCodeBlock)
	reg.Register(extensionast.KindTable, r.renderTable)
}

// renderTable 用可横向滚动的容器包裹表格：普通表格铺满可用宽度，超宽表格在容器内横向滚动。
func (r *codeHighlightRenderer) renderTable(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if entering {
		_, _ = w.WriteString(`<div class="pm-markdown-table-wrap"><table>`)
	} else {
		_, _ = w.WriteString("</table></div>\n")
	}
	return ast.WalkContinue, nil
}

func (r *codeHighlightRenderer) renderFencedCodeBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	n := node.(*ast.FencedCodeBlock)
	language := strings.ToLower(strings.TrimSpace(string(n.Language(source))))
	writeHighlightedBlock(w, string(n.Text(source)), language)
	return ast.WalkContinue, nil
}

func (r *codeHighlightRenderer) renderCodeBlock(w util.BufWriter, source []byte, node ast.Node, entering bool) (ast.WalkStatus, error) {
	if !entering {
		return ast.WalkContinue, nil
	}
	writeHighlightedBlock(w, string(node.Text(source)), "")
	return ast.WalkContinue, nil
}

func writeHighlightedBlock(w util.BufWriter, code, language string) {
	highlighted, class := highlightCode(code, language)
	_, _ = w.WriteString(`<pre><code class="`)
	_, _ = w.WriteString(html.EscapeString(class))
	_, _ = w.WriteString(`">`)
	_, _ = w.WriteString(highlighted)
	_, _ = w.WriteString("</code></pre>\n")
}

func highlightCode(code, language string) (string, string) {
	safeLang := safeLanguageRe.ReplaceAllString(language, "")
	var lexer chroma.Lexer
	known := false
	if safeLang != "" {
		if found := lexers.Get(safeLang); found != nil {
			lexer = found
			known = true
		}
	}
	if lexer == nil && len(code) <= maxAutoDetectLength {
		lexer = lexers.Analyse(code)
	}
	if lexer == nil {
		if fallback := lexers.Get("plaintext"); fallback != nil {
			lexer = fallback
		} else {
			lexer = lexers.Fallback
		}
	}
	class := "hljs"
	if known && safeLang != "" {
		class = "hljs language-" + safeLang
	}
	iterator, err := chroma.Coalesce(lexer).Tokenise(nil, code)
	if err != nil {
		return html.EscapeString(code), class
	}
	var b strings.Builder
	for _, token := range iterator.Tokens() {
		if token.Value == "" {
			continue
		}
		escaped := html.EscapeString(token.Value)
		if cls := tokenCSSClass(token.Type); cls == "" {
			b.WriteString(escaped)
		} else {
			b.WriteString(`<span class="`)
			b.WriteString(cls)
			b.WriteString(`">`)
			b.WriteString(escaped)
			b.WriteString(`</span>`)
		}
	}
	return b.String(), class
}

// tokenCSSClass maps Chroma token types onto the hljs-* classes styled by markdown.css.
func tokenCSSClass(t chroma.TokenType) string {
	switch {
	case t.InCategory(chroma.Comment):
		return "hljs-comment"
	case t.InCategory(chroma.Keyword):
		return "hljs-keyword"
	case t.InCategory(chroma.LiteralString):
		return "hljs-string"
	case t.InCategory(chroma.LiteralNumber):
		return "hljs-number"
	case t == chroma.NameFunction || t == chroma.NameClass || t.InSubCategory(chroma.NameFunction):
		return "hljs-title"
	case t == chroma.NameAttribute || t == chroma.NameProperty || t == chroma.NameVariable || t.InSubCategory(chroma.NameVariable) || t.InSubCategory(chroma.NameBuiltin):
		return "hljs-attr"
	case t == chroma.NameTag:
		return "hljs-keyword"
	case t == chroma.NameConstant || t == chroma.NameDecorator:
		return "hljs-literal"
	case t == chroma.NameBuiltin:
		return "hljs-attr"
	case t.InCategory(chroma.Name):
		return "hljs-attr"
	case t == chroma.OperatorWord:
		return "hljs-keyword"
	default:
		return ""
	}
}

var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(
		rendererhtml.WithHardWraps(),
		renderer.WithNodeRenderers(util.Prioritized(&codeHighlightRenderer{}, 500)),
	),
)

var mdPolicy = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^[a-zA-Z0-9 _+#.-]+$`)).OnElements("code", "pre", "span", "div")
	return p
}()

// renderMarkdown 用可复用的 bytes.Buffer 承接 Goldmark 输出，避免每次预览都分配缓冲；
// 超过 256KB 的大缓冲直接丢弃，防止池长期占用内存。
var mdBufferPool = sync.Pool{New: func() any { return &bytes.Buffer{} }}

func renderMarkdown(markdown string) string {
	buf := mdBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	defer func() {
		if cap(buf.Bytes()) <= 256*1024 {
			buf.Reset()
			mdBufferPool.Put(buf)
		}
	}()
	if err := md.Convert([]byte(markdown), buf); err != nil {
		return ""
	}
	return string(mdPolicy.SanitizeBytes([]byte(highlightTemplateVars(buf.String()))))
}

var (
	templateVarRe = regexp.MustCompile(`\{\{[^{}\n]{1,200}\}\}`)
	htmlTagRe     = regexp.MustCompile(`<[^>]*>`)
)

// highlightTemplateVars wraps prompt template variables ({{name | default(...)}}) in
// <span class="pm-var">...</span> for Markdown previews, skipping code blocks and inline code.
func highlightTemplateVars(rendered string) string {
	var b strings.Builder
	inCode := 0
	pos := 0
	writeText := func(text string) {
		if inCode == 0 && strings.Contains(text, "{{") {
			text = templateVarRe.ReplaceAllString(text, `<span class="pm-var">$0</span>`)
		}
		b.WriteString(text)
	}
	for _, loc := range htmlTagRe.FindAllStringIndex(rendered, -1) {
		writeText(rendered[pos:loc[0]])
		tag := rendered[loc[0]:loc[1]]
		lower := strings.ToLower(tag)
		if strings.HasPrefix(lower, "<pre") || strings.HasPrefix(lower, "<code") {
			inCode++
		}
		if strings.HasPrefix(lower, "</pre") || strings.HasPrefix(lower, "</code") {
			if inCode > 0 {
				inCode--
			}
		}
		b.WriteString(tag)
		pos = loc[1]
	}
	writeText(rendered[pos:])
	return b.String()
}
