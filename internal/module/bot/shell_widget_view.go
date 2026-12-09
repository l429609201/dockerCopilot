package bot

import (
	_ "embed"
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// 将固定页面随程序打包，容器输出绝不拼接进 HTML 或脚本。
//
//go:embed shell_widget_view.html
var shellWidgetPage string

func shellWidgetHTML() string { return shellWidgetPage }

type widgetFrame struct {
	Token  string `json:"n"`
	Title  string `json:"t"`
	Output string `json:"o"`
}

// 按最终 JSON 的 UTF-8 字节数截取最新输出，保留完整字符（包括转义后的大小）。
func shellWidgetData(token, title, output string) string {
	title = strings.ToValidUTF8(title, "�")
	if len(title) > 96 {
		title = title[:96]
		for !utf8.ValidString(title) {
			title = title[:len(title)-1]
		}
	}
	tail := []rune(strings.ToValidUTF8(utf8Tail(output, 1024), "�"))
	lo, hi := 0, len(tail)
	encode := func(n int) string {
		b, _ := json.Marshal(widgetFrame{token, title, string(tail[len(tail)-n:])})
		return string(b)
	}
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if len(encode(mid)) <= 1024 {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return encode(lo)
}
