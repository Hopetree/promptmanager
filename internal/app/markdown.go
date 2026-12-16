package app

import (
	"bytes"
	"regexp"
	"sync"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/renderer/html"
)

var md = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(html.WithHardWraps()),
)

var mdPolicy = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowAttrs("class").Matching(regexp.MustCompile(`^[a-zA-Z0-9 _-]+$`)).OnElements("code", "pre", "span", "div")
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
	return string(mdPolicy.SanitizeBytes(buf.Bytes()))
}
