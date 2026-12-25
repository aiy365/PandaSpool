package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	"pandaspool/internal/store"
)

var pomoLoc = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Shanghai"); err == nil {
		return loc
	}
	return time.FixedZone("CST", 8*3600)
}()

func pomoTodayAt(t time.Time) string {
	return t.In(pomoLoc).Format("2006-01-02")
}

func (s *Server) now() time.Time {
	if s != nil && s.pomoNow != nil {
		return s.pomoNow()
	}
	return time.Now()
}

func pomodoroNormalizedCfg(cfg store.Settings) store.Settings {
	if cfg.Pomodoro.WorkMin <= 0 {
		cfg.Pomodoro.WorkMin = 25
	}
	if cfg.Pomodoro.BreakMin <= 0 {
		cfg.Pomodoro.BreakMin = 5
	}
	if cfg.Pomodoro.LongBreakMin <= 0 {
		cfg.Pomodoro.LongBreakMin = 15
	}
	if cfg.Pomodoro.LongEvery <= 0 {
		cfg.Pomodoro.LongEvery = 4
	}
	return cfg
}

// 番茄钟：状态机跑在中枢（持久化到 meta，重启不丢），Node B 屏幕 / 网页 / 手机都是遥控器+显示器。
// 设备每轮询 /api/desk 拿 {phase, ends_at, server_time}，本地按 server_time 偏移每秒走秒，
// 不依赖中枢每秒推送；按钮通过 /api/pomodoro/action 回传。
type pomodoroState struct {
	Phase     string `json:"phase"` // idle | work | break | long_break
	Paused    bool   `json:"paused"`
	EndsAt    int64  `json:"ends_at"`    // unix 秒；idle 时为 0
	Remaining int    `json:"remaining"`  // 暂停时剩余秒
	Round     int    `json:"round"`      // 当前第几轮（1 起）
	DoneToday int    `json:"done_today"` // 今日完成番茄数
	Day       string `json:"day"`        // done_today 归零依据 YYYY-MM-DD（Asia/Shanghai）
}

const pomodoroMetaKey = "pomodoro"

func (s *Server) pomodoroLoad() pomodoroState {
	return s.pomodoroLoadAt(s.now())
}

func (s *Server) pomodoroLoadAt(now time.Time) pomodoroState {
	var st pomodoroState
	if raw, err := s.st.GetMeta(pomodoroMetaKey); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &st)
	}
	today := pomoTodayAt(now)
	prevDay := st.Day
	if st.Day != today {
		st.Day, st.DoneToday = today, 0
		if prevDay != "" {
			s.pomodoroSave(st)
		}
	}
	if st.Phase == "" {
		st.Phase = "idle"
	}
	if st.Remaining < 0 {
		st.Remaining = 0
	}
	if st.DoneToday < 0 {
		st.DoneToday = 0
	}
	return st
}

func (s *Server) pomodoroSave(st pomodoroState) {
	b, _ := json.Marshal(st)
	_ = s.st.SetMeta(pomodoroMetaKey, string(b))
}

// pomodoroRunning 是否在计时（未暂停、非空闲）。
func (p pomodoroState) running() bool { return p.Phase != "" && p.Phase != "idle" && !p.Paused }

// remainingSec 当前剩余秒；idle 为 0。
func (p pomodoroState) remainingSec(now int64) int {
	switch {
	case p.Phase == "" || p.Phase == "idle":
		return 0
	case p.Paused:
		if p.Remaining < 0 {
			return 0
		}
		return p.Remaining
	}
	r := int(p.EndsAt - now)
	if r < 0 {
		r = 0
	}
	return r
}

// pomodoroView 给接口用的快照：状态 + 时长设置 + 服务器时间（设备用它校准本地走秒）。
func (s *Server) pomodoroView(cfg store.Settings) map[string]any {
	s.pomoMu.Lock()
	defer s.pomoMu.Unlock()
	return s.pomodoroViewLocked(cfg)
}

func (s *Server) pomodoroViewLocked(cfg store.Settings) map[string]any {
	cfg = pomodoroNormalizedCfg(cfg)
	nowT := s.now()
	st := s.pomodoroLoadAt(nowT)
	now := nowT.Unix()
	total := cfg.Pomodoro.WorkMin * 60
	if st.Phase == "break" {
		total = cfg.Pomodoro.BreakMin * 60
	} else if st.Phase == "long_break" {
		total = cfg.Pomodoro.LongBreakMin * 60
	}
	next := s.pomodoroNext(st.Phase, st.Round, cfg)
	return map[string]any{
		"phase":            st.Phase,
		"paused":           st.Paused,
		"ends_at":          st.EndsAt,
		"remaining":        st.remainingSec(now),
		"total":            total,
		"round":            st.Round,
		"done_today":       st.DoneToday,
		"long_every":       cfg.Pomodoro.LongEvery,
		"server_time":      now,
		"work_min":         cfg.Pomodoro.WorkMin,
		"break_min":        cfg.Pomodoro.BreakMin,
		"long_break_min":   cfg.Pomodoro.LongBreakMin,
		"next_phase":       next,
		"phase_label":      pomodoroPhaseLabel(st.Phase),
		"next_phase_label": pomodoroPhaseLabel(next),
	}
}

func pomodoroPhaseLabel(phase string) string {
	switch phase {
	case "work":
		return "专注"
	case "break":
		return "短休息"
	case "long_break":
		return "长休息"
	}
	return "待开始"
}

// pomodoroNext 一个阶段结束后的下一阶段：专注→（每 long_every 个一次长休息｜短休息）；休息→idle。
func (s *Server) pomodoroNext(phase string, round int, cfg store.Settings) string {
	cfg = pomodoroNormalizedCfg(cfg)
	if phase == "work" {
		if round <= 0 {
			round = 1
		}
		if cfg.Pomodoro.LongEvery > 0 && round%cfg.Pomodoro.LongEvery == 0 {
			return "long_break"
		}
		return "break"
	}
	return "idle"
}

func (s *Server) pomodoroMinutes(phase string, cfg store.Settings) int {
	cfg = pomodoroNormalizedCfg(cfg)
	switch phase {
	case "work":
		return cfg.Pomodoro.WorkMin
	case "break":
		return cfg.Pomodoro.BreakMin
	case "long_break":
		return cfg.Pomodoro.LongBreakMin
	}
	return 0
}

// pomodoroFinish 结束当前阶段并进入下一阶段（正常到点或"跳过"都走这里）。
// Round 语义：专注中 = 当前轮次；休息/空闲 = 下一轮次。长休息按"刚完成的那一轮"是否被 long_every 整除判断。
func (s *Server) pomodoroFinish(st *pomodoroState, cfg store.Settings) {
	cfg = pomodoroNormalizedCfg(cfg)
	now := s.now().Unix()
	finished := st.Phase
	completedRound := st.Round
	if completedRound <= 0 {
		completedRound = 1
	}
	next := s.pomodoroNext(finished, completedRound, cfg)
	if finished == "work" {
		st.DoneToday++
		st.Round = completedRound + 1
	}
	if min := s.pomodoroMinutes(next, cfg); min > 0 {
		st.Phase, st.Paused, st.EndsAt, st.Remaining = next, false, now+int64(min*60), min*60
	} else {
		st.Phase, st.Paused, st.EndsAt, st.Remaining = "idle", false, 0, 0
	}
	s.pomodoroSave(*st)
	if cfg.Pomodoro.Notify {
		snap := *st
		go s.pomodoroNotify(finished, next, completedRound, snap, cfg)
	}
}

func (s *Server) pomodoroNotify(finished, next string, completedRound int, st pomodoroState, cfg store.Settings) {
	var title, desc string
	switch finished {
	case "work":
		title = fmt.Sprintf("🍅 第 %d 个番茄完成", completedRound)
		desc = fmt.Sprintf("今日已完成 %d 个。%s %d 分钟。", st.DoneToday, pomodoroPhaseLabel(next), s.pomodoroMinutes(next, cfg))
	default:
		title = "☕ 休息结束"
		desc = fmt.Sprintf("今日已完成 %d 个番茄，准备好就开始下一个。", st.DoneToday)
	}
	agentId := 1
	fmt.Sscanf(cfg.Automations.WeComAgentID, "%d", &agentId)
	toUser := "@all"
	if cfg.Automations.WeComToUser != "" {
		toUser = cfg.Automations.WeComToUser
	}
	payload := map[string]any{
		"touser":  toUser,
		"msgtype": "textcard",
		"agentid": agentId,
		"textcard": map[string]any{
			"title":       title,
			"description": desc,
			"url":         "https://3d.bstccc.cn/#/machine",
			"btntxt":      "查看详情",
		},
	}
	if _, err := s.weComAccessToken(cfg); err != nil {
		return
	}
	if err := s.weComSend(payload); err != nil {
		log.Printf("[pomodoro] 推送失败: %v", err)
	}
}

// pomodoroTick 每 10 秒由 automate 调一次：到点自动切换阶段。
func (s *Server) pomodoroTick() {
	s.pomoMu.Lock()
	defer s.pomoMu.Unlock()
	cfg := pomodoroNormalizedCfg(s.st.LoadSettings())
	nowT := s.now()
	st := s.pomodoroLoadAt(nowT)
	if st.running() && nowT.Unix() >= st.EndsAt {
		prevPhase := st.Phase
		s.pomodoroFinish(&st, cfg)
		log.Printf("[pomodoro] %s 结束 -> %s（今日 %d）", pomodoroPhaseLabel(prevPhase), st.Phase, st.DoneToday)
	}
}

// pomodoroAction start / pause / resume / toggle / skip / reset。
func (s *Server) pomodoroAction(action string) (map[string]any, error) {
	s.pomoMu.Lock()
	defer s.pomoMu.Unlock()
	return s.pomodoroActionLocked(action)
}

func (s *Server) pomodoroActionLocked(action string) (map[string]any, error) {
	cfg := pomodoroNormalizedCfg(s.st.LoadSettings())
	nowT := s.now()
	st := s.pomodoroLoadAt(nowT)
	now := nowT.Unix()
	switch action {
	case "start":
		if st.Phase == "" || st.Phase == "idle" {
			if st.Round <= 0 {
				st.Round = 1
			}
			dur := cfg.Pomodoro.WorkMin * 60
			st.Phase, st.Paused = "work", false
			st.EndsAt, st.Remaining = now+int64(dur), dur
		} else if st.Paused {
			rem := max(0, st.Remaining)
			st.Paused = false
			st.Remaining = rem
			st.EndsAt = now + int64(rem)
		} else {
			return nil, fmt.Errorf("番茄钟正在计时中")
		}
	case "pause":
		if !st.running() {
			return nil, fmt.Errorf("番茄钟没有在计时")
		}
		st.Remaining = st.remainingSec(now)
		st.Paused = true
	case "resume":
		if !st.Paused {
			return nil, fmt.Errorf("番茄钟没有暂停")
		}
		rem := max(0, st.Remaining)
		st.Paused = false
		st.Remaining = rem
		st.EndsAt = now + int64(rem)
	case "toggle":
		if st.Phase == "" || st.Phase == "idle" {
			return s.pomodoroActionLocked("start")
		}
		if st.Paused {
			return s.pomodoroActionLocked("resume")
		}
		return s.pomodoroActionLocked("pause")
	case "skip":
		if st.Phase == "" || st.Phase == "idle" {
			return nil, fmt.Errorf("番茄钟没有在计时")
		}
		s.pomodoroFinish(&st, cfg)
		return s.pomodoroViewLocked(cfg), nil
	case "reset":
		st = pomodoroState{Phase: "idle", DoneToday: st.DoneToday, Day: st.Day}
	default:
		return nil, fmt.Errorf("不认识的番茄钟操作: %s", action)
	}
	s.pomodoroSave(st)
	return s.pomodoroViewLocked(cfg), nil
}

// ---- HTTP ----

// pomodoroStatus GET /api/pomodoro — 当前状态（会话 / AI 令牌 / 桌面令牌任一）。
func (s *Server) pomodoroStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.pomodoroView(s.st.LoadSettings()))
}

// pomodoroActionHandler POST /api/pomodoro/action {"action":"start|pause|resume|toggle|skip|reset"}
func (s *Server) pomodoroActionHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	v, err := s.pomodoroAction(req.Action)
	if err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	v["ok"] = true
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
