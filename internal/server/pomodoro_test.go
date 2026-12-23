package server

import (
	"testing"
	"time"

	"pandaspool/internal/store"
)

func newPomoServer(t *testing.T) *Server {
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return &Server{st: st}
}

func TestPomodoroLifecycle(t *testing.T) {
	s := newPomoServer(t)
	// 空闲 → 开始专注
	v, err := s.pomodoroAction("start")
	if err != nil {
		t.Fatal(err)
	}
	if v["phase"] != "work" || v["remaining"] != 25*60 || v["round"] != 1 {
		t.Fatalf("start: %v", v)
	}
	// 重复开始应拒绝
	if _, err := s.pomodoroAction("start"); err == nil {
		t.Fatal("计时中再点开始应拒绝")
	}
	// 暂停 / 继续
	if _, err := s.pomodoroAction("pause"); err != nil {
		t.Fatal(err)
	}
	v = s.pomodoroView(s.st.LoadSettings())
	if v["paused"] != true || v["remaining"].(int) <= 0 || v["remaining"].(int) > 25*60 {
		t.Fatalf("pause: %v", v)
	}
	if _, err := s.pomodoroAction("resume"); err != nil {
		t.Fatal(err)
	}
	if v = s.pomodoroView(s.st.LoadSettings()); v["paused"] != false {
		t.Fatalf("resume: %v", v)
	}
	// 跳过专注 → 短休息，今日 +1，轮次 +1
	v, _ = s.pomodoroAction("skip")
	if v["phase"] != "break" || v["remaining"] != 5*60 || v["done_today"] != 1 || v["round"] != 2 {
		t.Fatalf("skip work: %v", v)
	}
	// toggle 在休息计时中 = 暂停
	v, _ = s.pomodoroAction("toggle")
	if v["paused"] != true {
		t.Fatalf("toggle pause: %v", v)
	}
	// 重置 → 空闲，保留今日完成数
	v, _ = s.pomodoroAction("reset")
	if v["phase"] != "idle" || v["done_today"] != 1 {
		t.Fatalf("reset: %v", v)
	}
}

func TestPomodoroTickTransitionsAndLongBreak(t *testing.T) {
	s := newPomoServer(t)
	cfg := s.st.LoadSettings()
	cfg.Pomodoro.LongEvery = 2
	cfg.Pomodoro.Notify = false
	_ = s.st.SaveSettings(cfg)

	// 第 1 个番茄到点 → 短休息
	_, _ = s.pomodoroAction("start")
	st := s.pomodoroLoad()
	st.EndsAt = time.Now().Unix() - 1
	s.pomodoroSave(st)
	s.pomodoroTick()
	if st = s.pomodoroLoad(); st.Phase != "break" || st.Round != 2 || st.DoneToday != 1 {
		t.Fatalf("tick 1: %+v", st)
	}
	// 休息到点 → 空闲
	st.EndsAt = time.Now().Unix() - 1
	s.pomodoroSave(st)
	s.pomodoroTick()
	if st = s.pomodoroLoad(); st.Phase != "idle" {
		t.Fatalf("tick 2: %+v", st)
	}
	// 第 2 个番茄到点 → 长休息（long_every=2）
	_, _ = s.pomodoroAction("start")
	st = s.pomodoroLoad()
	st.EndsAt = time.Now().Unix() - 1
	s.pomodoroSave(st)
	s.pomodoroTick()
	if st = s.pomodoroLoad(); st.Phase != "long_break" || st.Round != 3 || st.DoneToday != 2 {
		t.Fatalf("tick 3: %+v", st)
	}
	v := s.pomodoroView(s.st.LoadSettings())
	if v["remaining"] != 15*60 || v["phase_label"] != "长休息" {
		t.Fatalf("long break view: %v", v)
	}
}
