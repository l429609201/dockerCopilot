package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/filters"
	"github.com/l429609201/dockerCopilot/internal/module/telegram"
	MyType "github.com/l429609201/dockerCopilot/internal/types"
	"github.com/zeromicro/go-zero/core/logx"
)

// 会话固定使用创建时的客户端；测试可用内存传输验证切换顺序。
type shellClient interface {
	SendShellWidget(int64, string, string) (int64, error)
	EditShellWidget(int64, int64, string) error
	DeleteMessage(int64, int64) error
	SendMessageReturnID(int64, string, *telegram.InlineKeyboardMarkup) (int64, error)
	EditMessageText(int64, int64, string, *telegram.InlineKeyboardMarkup) error
	EditRichMessage(int64, int64, string, *telegram.InlineKeyboardMarkup) error
	SendRichMessageReturnID(int64, string, *telegram.InlineKeyboardMarkup) (int64, error)
}

// 调用方持有 renderMu。首次发送结果不确定时绝不重发或切换到另一个 exec。
func renderShellWidget(s *shellSession, initial bool) error {
	s.mu.Lock()
	if s.closed || (!initial && time.Now().Before(s.nextEdit)) {
		s.mu.Unlock()
		return nil
	}
	data := shellWidgetData(s.token, s.name, s.output.text)
	id := s.resultMsgID
	unchanged := s.lastShown == data
	s.mu.Unlock()
	if initial {
		if id != 0 {
			return errors.New("终端组件已建立")
		}
		id, err := s.client.SendShellWidget(s.chatID, shellWidgetHTML(), data)
		if err != nil {
			return err
		}
		if id <= 0 || id == s.menuID {
			return errors.New("未获得独立的终端组件消息 ID")
		}
		s.mu.Lock()
		if s.closed {
			// 在途发送与 /exit 或服务停止交错：来源菜单仍在，只回收刚确认的组件。
			s.mu.Unlock()
			_ = s.client.DeleteMessage(s.chatID, id)
			return nil
		}
		s.resultMsgID = id
		s.lastShown = data
		s.nextEdit = time.Now().Add(time.Second)
		s.mu.Unlock()
		// 只删除触发本会话的确切菜单，绝不寻找聊天中的最新消息。
		if err := s.client.DeleteMessage(s.chatID, s.menuID); err != nil {
			logx.Errorf("Telegram 终端来源菜单未删除: %v", err)
		}
		return nil
	}
	if id <= 0 || unchanged {
		return nil
	}
	err := s.client.EditShellWidget(s.chatID, id, data)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.lastShown = data
	}
	s.deferEditLocked(err)
	return err
}

// 编辑完成后再计算节流时间；明确的服务端限流优先于本地退避。
func (s *shellSession) deferEditLocked(err error) {
	delay := time.Second
	if err == nil {
		s.editBackoff = 0
	} else {
		s.editBackoff = min(30*time.Second, max(2*time.Second, 2*s.editBackoff))
		delay = max(s.editBackoff, telegram.RetryAfter(err))
	}
	s.nextEdit = time.Now().Add(delay)
}

// 退出时不枚举所有容器或刷新镜像缓存；主机不可达时有界返回到导航页。
func (b *Bot) lookupShellContainer(id, host string) (MyType.Container, bool) {
	if b.svcCtx == nil || b.svcCtx.DockerManager == nil {
		return MyType.Container{}, false
	}
	cli, ok := b.svcCtx.DockerManager.GetClient(host)
	if !ok {
		return MyType.Container{}, false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	list, err := cli.ContainerList(ctx, container.ListOptions{All: true, Filters: filters.NewArgs(filters.Arg("id", id))})
	if err == nil && len(list) == 1 && list[0].ID == id {
		return MyType.Container{Container: list[0], HostID: host, HostName: host}, true
	}
	return MyType.Container{}, false
}

// 已关闭的组件不能再输入。菜单发送失败时保留组件，用户仍可用 /menu 恢复。
func (b *Bot) restoreWidgetMenu(s *shellSession, main bool, lookup func(string, string) (MyType.Container, bool)) {
	s.mu.Lock()
	widgetID := s.resultMsgID
	s.mu.Unlock()
	if widgetID <= 0 && !main {
		return
	} // 尚未换页，原菜单仍在。
	text, kb := "<b>DockerCopilot 控制台</b>\n请选择操作：", mainMenuKeyboard()
	if !main {
		c, ok := lookup(s.id, s.hostID)
		if ok && c.ID == s.id {
			text, kb = containerPanelView(c, s.hostID, s.back)
		} else {
			text = "暂时无法读取容器 " + escapeHTML(s.name) + " 的状态。"
			panel := fmt.Sprintf("panel|%s|%s|%s", s.id, s.name, encodeHostRef(s.hostID))
			kb = &telegram.InlineKeyboardMarkup{InlineKeyboard: [][]telegram.InlineKeyboardButton{{{Text: "重新打开容器面板", CallbackData: panel}}, {{Text: "⬅ 返回列表", CallbackData: s.back}}}}
		}
	}
	kb, err := b.encodeKeyboard(s.chatID, kb)
	if err != nil {
		logx.Errorf("Telegram 终端菜单生成失败: %v", err)
		return
	}
	id, err := s.client.SendMessageReturnID(s.chatID, text, kb)
	if err != nil || id <= 0 || id == widgetID || id == s.menuID {
		logx.Errorf("Telegram 终端菜单未确认送达: %v", err)
		return
	}
	if !main {
		b.rememberMenu(s.chatID, id, s.back)
	}
	if widgetID > 0 {
		if err := s.client.DeleteMessage(s.chatID, widgetID); err != nil {
			logx.Errorf("Telegram 已关闭终端组件未删除: %v", err)
		}
	}
}

// 组件只接受固定控制键，普通命令仍只走聊天消息的身份校验和输入队列。
func (b *Bot) handleShellWidget(q *telegram.WidgetQuery) {
	if q == nil || q.ID == "" || q.Type.Type != "data" || q.Chat == nil || q.Chat.Type != "private" || q.From == nil || q.From.IsBot || q.Chat.ID != q.From.ID {
		return
	}
	token, action, ok := strings.Cut(q.Data, ":")
	if !ok || token == "" {
		return
	}
	s := b.getShell(q.Chat.ID)
	if s == nil || !s.widget || !s.authorized(q.Chat.ID, q.From.ID, q.MessageID, token) {
		return
	}
	var key string
	switch action {
	case "ctrlc":
		key = "\x03"
	case "tab":
		key = "\t"
	case "enter":
		key = "\r"
	case "up":
		key = "\x1b[A"
	case "down":
		key = "\x1b[B"
	case "close":
		b.finishShell(q.Chat.ID, s)
		return
	default:
		return
	}
	b.enqueueShell(s, shellInput{data: key})
}
