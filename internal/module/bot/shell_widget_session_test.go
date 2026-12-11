package bot

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/l429609201/dockerCopilot/internal/module/telegram"
	MyType "github.com/l429609201/dockerCopilot/internal/types"
)

type widgetRecorder struct {
	shellClient               // 未实现的旧接口被调用会使测试失败。
	calls                     []string
	widgetID, menuID          int64
	sendErr, editErr, menuErr error
	duringSend                func()
	lastData, menuText        string
	menuKB                    *telegram.InlineKeyboardMarkup
}

func (r *widgetRecorder) SendShellWidget(chat int64, html, data string) (int64, error) {
	r.calls = append(r.calls, "send-widget")
	if r.duringSend != nil {
		r.duringSend()
	}
	return r.widgetID, r.sendErr
}
func (r *widgetRecorder) DeleteMessage(chat, id int64) error {
	r.calls = append(r.calls, fmt.Sprintf("delete:%d", id))
	return nil
}
func (r *widgetRecorder) EditShellWidget(chat, id int64, data string) error {
	r.calls = append(r.calls, fmt.Sprintf("edit:%d", id))
	r.lastData = data
	return r.editErr
}
func (r *widgetRecorder) SendMessageReturnID(chat int64, text string, kb *telegram.InlineKeyboardMarkup) (int64, error) {
	r.calls = append(r.calls, "send-menu")
	r.menuKB = kb
	r.menuText = text
	return r.menuID, r.menuErr
}
func (r *widgetRecorder) EditRichMessage(chat, id int64, html string, kb *telegram.InlineKeyboardMarkup) error {
	r.calls = append(r.calls, fmt.Sprintf("legacy:%d", id))
	return nil
}
func widgetFixture(r *widgetRecorder) *shellSession {
	return &shellSession{id: "container-full-id", name: "original", hostID: "remote", chatID: 4, ownerID: 4, token: "nonce", widget: true, menuID: 10, back: "instcontainers|h:cmVtb3Rl|2", client: r, input: make(chan shellInput, 32), done: make(chan struct{})}
}

func TestWidgetSwitchAndRestore(t *testing.T) {
	for _, fail := range []bool{false, true} {
		r := &widgetRecorder{widgetID: 20, menuID: 30}
		if fail {
			r.menuErr = errors.New("not confirmed")
		}
		s := widgetFixture(r)
		b := &Bot{}
		if err := b.renderShell(s, true); err != nil {
			t.Fatal(err)
		}
		s.close()
		b.restoreWidgetMenu(s, false, func(id, host string) (MyType.Container, bool) {
			if id != s.id || host != "remote" {
				t.Fatal("目标容器改变")
			}
			var c MyType.Container
			c.ID, c.Names, c.State = id, []string{"/renamed"}, "running"
			return c, true
		})
		want := []string{"send-widget", "delete:10", "send-menu"}
		if !fail {
			want = append(want, "delete:20")
		}
		if !reflect.DeepEqual(r.calls, want) {
			t.Fatal(r.calls)
		}
		if !strings.Contains(r.menuText, "renamed") {
			t.Fatal(r.menuText)
		}
		found := false
		for _, row := range r.menuKB.InlineKeyboard {
			for _, button := range row {
				payload := b.callbackStore[button.CallbackData].Payload
				if payload == "execp|container-full-id|renamed|h:cmVtb3Rl" {
					found = true
				}
			}
		}
		if !found {
			t.Fatal("没有绑定远程主机的终端入口")
		}
		if !fail && b.returnMenu(4, 30) != s.back {
			t.Fatal("来源页丢失")
		}
	}
}
func TestWidgetRestoreUnavailableHostKeepsContainerRoute(t *testing.T) {
	r := &widgetRecorder{menuID: 30}
	s := widgetFixture(r)
	s.resultMsgID = 20
	b := &Bot{}
	b.restoreWidgetMenu(s, false, b.lookupShellContainer)
	if !reflect.DeepEqual(r.calls, []string{"send-menu", "delete:20"}) {
		t.Fatal(r.calls)
	}
	payload := b.callbackStore[r.menuKB.InlineKeyboard[0][0].CallbackData].Payload
	if payload != "panel|container-full-id|original|h:cmVtb3Rl" {
		t.Fatal(payload)
	}
}

func TestWidgetInitialAmbiguityAndConcurrentExit(t *testing.T) {
	for _, r := range []*widgetRecorder{{widgetID: 20, sendErr: errors.New("response lost")}, {}, {widgetID: 10}} {
		s := widgetFixture(r)
		if err := renderShellWidget(s, true); err == nil || len(r.calls) != 1 || s.resultMsgID != 0 {
			t.Fatalf("不确定的界面被接受: %v %v", err, r.calls)
		}
		if (&Bot{}).enqueueShell(s, shellInput{data: "bad"}) {
			t.Fatal("提前接受输入")
		}
	}
	r := &widgetRecorder{widgetID: 20}
	s := widgetFixture(r)
	r.duringSend = func() { s.close() }
	if err := renderShellWidget(s, true); err != nil || !reflect.DeepEqual(r.calls, []string{"send-widget", "delete:20"}) {
		t.Fatal(r.calls, err)
	}
}
func TestWidgetQueriesRequireBoundNamedAction(t *testing.T) {
	r := &widgetRecorder{}
	s := widgetFixture(r)
	s.resultMsgID = 20
	b := &Bot{shells: map[int64]*shellSession{4: s}}
	query := func() telegram.WidgetQuery {
		return telegram.WidgetQuery{ID: "qid", Type: telegram.WidgetQueryType{Type: "data"}, From: &telegram.User{ID: 4}, Chat: &telegram.Chat{ID: 4, Type: "private"}, MessageID: 20, Data: "nonce:enter"}
	}
	for _, change := range []func(*telegram.WidgetQuery){func(q *telegram.WidgetQuery) { q.From.ID++ }, func(q *telegram.WidgetQuery) { q.Chat.ID++ }, func(q *telegram.WidgetQuery) { q.From.IsBot = true }, func(q *telegram.WidgetQuery) { q.Chat.Type = "group" }, func(q *telegram.WidgetQuery) { q.Data = "nonce:echo hi" }, func(q *telegram.WidgetQuery) { q.Data = "old:close" }, func(q *telegram.WidgetQuery) { q.MessageID = 10 }, func(q *telegram.WidgetQuery) { q.Type.Type = "other" }, func(q *telegram.WidgetQuery) { q.From = nil }, func(q *telegram.WidgetQuery) { q.Chat = nil }} {
		q := query()
		change(&q)
		b.handleShellWidget(&q)
		if s.closed || len(s.input) != 0 {
			t.Fatal("越权控制被接受")
		}
	}
	for act, key := range map[string]string{"ctrlc": "\x03", "tab": "\t", "enter": "\r", "up": "\x1b[A", "down": "\x1b[B"} {
		q := query()
		q.Data = "nonce:" + act
		b.handleShellWidget(&q)
		select {
		case in := <-s.input:
			if in.data != key || in.history || in.messageID != 0 {
				t.Fatal(in)
			}
		default:
			t.Fatal("控制键丢失", act)
		}
	}
}
func TestWidgetEditsThrottledAndLegacySeparate(t *testing.T) {
	r := &widgetRecorder{widgetID: 20}
	s := widgetFixture(r)
	b := &Bot{}
	if err := b.renderShell(s, true); err != nil {
		t.Fatal(err)
	}
	s.output.text = "1"
	_ = b.renderShell(s, false)
	s.output.text = "2"
	s.nextEdit = time.Time{}
	r.editErr = errors.New("offline")
	if b.renderShell(s, false) == nil {
		t.Fatal("未返回失败")
	}
	if s.editBackoff < 2*time.Second {
		t.Fatal(s.editBackoff)
	}
	s.output.text = "3"
	_ = b.renderShell(s, false)
	if len(r.calls) != 3 {
		t.Fatal(r.calls)
	}
	s.nextEdit = time.Time{}
	r.editErr = nil
	_ = b.renderShell(s, false)
	if !strings.Contains(r.lastData, `"3"`) || s.editBackoff != 0 {
		t.Fatal(r.lastData)
	}
	s.nextEdit = time.Time{}
	_ = b.renderShell(s, false)
	if len(r.calls) != 4 {
		t.Fatal(r.calls)
	}
	s.widget = false
	s.resultMsgID = 10
	_ = b.renderShell(s, true)
	if r.calls[4] != "legacy:10" {
		t.Fatal(r.calls)
	}
}
