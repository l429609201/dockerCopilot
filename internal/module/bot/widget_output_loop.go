package bot

import "time"

// 从第一块输出开始短暂合并回显和结果，持续输出不会推迟首帧。
// 请求失败时即使没有后续输出也重试最新帧；最早编辑时间由限流策略提供。
func widgetOutputLoop(done <-chan struct{}, ready <-chan struct{}, next func() time.Time, render func() error) {
	for {
		select {
		case <-done:
			return
		case <-ready:
		}
		for {
			delay := max(25*time.Millisecond, time.Until(next()))
			timer := time.NewTimer(delay)
			select {
			case <-done:
				timer.Stop()
				return
			case <-timer.C:
			}
			// 合并等待期间的所有通知。渲染期间的新输出则留给下一轮。
			select {
			case <-ready:
			default:
			}
			if render() == nil {
				break
			}
		}
	}
}
