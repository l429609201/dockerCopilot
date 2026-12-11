package telegram

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"
)

// 使用内存传输验证完整请求，防止终端状态流入可共享的 public_data。
func TestShellWidgetContract(t *testing.T) {
	const html = `<pre>终端</pre>`
	const data = `{"output":"<test>"}`
	for _, tc := range []struct {
		method, payload, result string
		run                     func(*Client) error
	}{
		{"sendWidget", `{"chat_id":42,"html":"<pre>终端</pre>","allow_queries":true,"caption":"容器 Shell · 在聊天框发送命令，输入 /exit 关闭并返回。","chat_data":"{\"output\":\"<test>\"}"}`, `{"message_id":123}`, func(c *Client) error {
			id, err := c.SendShellWidget(42, html, data)
			if err == nil && id != 123 {
				return fmt.Errorf("message_id=%d", id)
			}
			return err
		}},
		{"editMessageWidgetData", `{"chat_id":42,"message_id":123,"chat_data":""}`, `true`, func(c *Client) error { return c.EditShellWidget(42, 123, "") }},
		{"answerWidgetQuery", `{"widget_query_id":"q1"}`, `true`, func(c *Client) error { return c.AnswerWidgetQuery("q1") }},
		{"getUpdates", `{"offset":5,"timeout":30,"allowed_updates":["message","callback_query","widget_query"]}`, `[{"update_id":6,"widget_query":{"id":"q1","from":{"id":51},"chat":{"id":42,"type":"private"},"message_id":123,"data":"refresh","type":{"type":"data"}}},{"update_id":7,"widget_query":{"inline_message_id":"inline","type":{"type":"sign_data"}}}]`, func(c *Client) error {
			updates, err := c.GetUpdates(5, 30)
			if err != nil {
				return err
			}
			if len(updates) != 2 {
				return fmt.Errorf("updates=%v", updates)
			}
			q := updates[0].WidgetQuery
			if q == nil || q.From == nil || q.From.ID != 51 || q.Chat == nil || q.Chat.Type != "private" || updates[0].ChatID() != 42 || q.ID != "q1" || q.MessageID != 123 || q.Data != "refresh" || q.Type.Type != "data" || updates[1].ChatID() != 0 {
				return fmt.Errorf("updates=%+v", updates)
			}
			return nil
		}},
	} {
		t.Run(tc.method, func(t *testing.T) {
			c := testClient(func(r *http.Request) (*http.Response, error) {
				if r.Method != "POST" || r.URL.Path != "/bot123:secret/"+tc.method || r.Header.Get("Content-Type") != "application/json" {
					t.Fatal("请求方法或类型不匹配")
				}
				var got, want map[string]interface{}
				if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal([]byte(tc.payload), &want); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(want, got) {
					t.Fatalf("payload=%v want=%v", got, want)
				}
				return fakeResponse(200, `{"ok":true,"result":`+tc.result+`}`), nil
			})
			if err := tc.run(c); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestWidgetEditRateLimit(t *testing.T) {
	calls := 0
	c := testClient(func(*http.Request) (*http.Response, error) {
		calls++
		return fakeResponse(429, `{"ok":false,"error_code":429,"parameters":{"retry_after":4}}`), nil
	})
	err := c.EditShellWidget(42, 123, "state")
	if calls != 1 || RetryAfter(fmt.Errorf("edit: %w", err)) != 4*time.Second || RetryAfter(nil) != 0 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
}
