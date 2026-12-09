package bot

import (
	"errors"
	"testing"
	"time"
)

func TestWidgetOutputWakeAndBackoff(t *testing.T) {
	done, ready, ended := make(chan struct{}), make(chan struct{}, 1), make(chan struct{})
	calls := make(chan time.Time, 3)
	start := time.Now()
	deadline := start.Add(70 * time.Millisecond)
	go func() {
		defer close(ended)
		attempt := 0
		widgetOutputLoop(done, ready, func() time.Time { return deadline }, func() error {
			now := time.Now()
			calls <- now
			attempt++
			if attempt == 1 {
				deadline = now.Add(80 * time.Millisecond)
				return errors.New("模拟限流")
			}
			return nil
		})
	}()
	defer func() { close(done); <-ended }()
	ready <- struct{}{}
	take := func() time.Time {
		select {
		case now := <-calls:
			return now
		case <-time.After(2 * time.Second):
			t.Fatal("未刷新")
			return time.Time{}
		}
	}
	first, second := take(), take()
	if first.Sub(start) < 70*time.Millisecond || second.Sub(first) < 80*time.Millisecond {
		t.Fatal("提前刷新")
	}
	select {
	case <-calls:
		t.Fatal("无新输出仍在刷新")
	case <-time.After(60 * time.Millisecond):
	}
}
