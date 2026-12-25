package server

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/tls"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/sessions"
	"pandaspool/internal/bambu"
	"pandaspool/internal/ewelink"
	"pandaspool/internal/ezviz"
	"pandaspool/internal/store"
	"pandaspool/internal/weather"
	"pandaspool/web"
)

var (
	ipifyHTTPClient = &http.Client{Timeout: 5 * time.Second}
	ipifyURL        = "https://api.ipify.org"
)

type Server struct {
	http.Server
	st     *store.Store
	sess   *sessions.CookieStore
	bambu  *bambu.Client
	ew     *ewelink.Client
	ez     *ezviz.Client
	wx     *weather.Client
	mu     sync.Mutex
	lastOn map[string]bool
	// 自动化下发失败后的退避：ref → 下一次允许尝试的时间 / 连续失败次数
	nextTry      map[string]time.Time
	switchFails  map[string]int
	lastAirPrune string
	lastMaintain time.Time
	stateTicks   int

	notifiedPrintEnd time.Time

	lastLoadedMu       sync.RWMutex
	lastLoadedFilament string

	specCacheMu   sync.Mutex
	specCacheList []bambu.CloudFilament
	specCacheAt   time.Time
	specFailAt    time.Time

	pomoMu  sync.Mutex
	pomoNow func() time.Time

	// 打印异常监控（printMonitorLoop）
	monitorMu     sync.Mutex
	monitorPrev   []byte
	monitorPrevAt time.Time
	monitorLast   *monitorResult

	ctx       context.Context
	cancel    context.CancelFunc
	stopCh    chan struct{}
	closeOnce sync.Once
	wg        sync.WaitGroup
}

func New(dataDir, listen string) (*Server, error) {
	st, err := store.Open(dataDir)
	if err != nil {
		return nil, err
	}
	secret, err := st.SessionSecret()
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	cs := sessions.NewCookieStore(secret)
	cs.Options = &sessions.Options{Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: 14 * 24 * 3600}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		st: st, sess: cs,
		bambu: bambu.New(), ew: ewelink.New(), ez: ezviz.New(), wx: weather.New(),
		lastOn: map[string]bool{}, nextTry: map[string]time.Time{}, switchFails: map[string]int{},
		ctx: ctx, cancel: cancel, stopCh: make(chan struct{}),
	}
	if val, err := st.GetMeta("last_loaded_filament"); err == nil && val != "" {
		s.lastLoadedFilament = val
	} else {
		// 历史样本自愈播种：若从未记录过，从 air_samples 历史中自动回填最近一次记录的有效耗材
		var histFilament string
		_ = st.DB.QueryRow(`SELECT json_extract(payload, '$.filament') FROM air_samples WHERE json_extract(payload, '$.filament') IS NOT NULL AND json_extract(payload, '$.filament') != '' ORDER BY ts DESC LIMIT 1`).Scan(&histFilament)
		histFilament = strings.TrimSpace(strings.TrimSuffix(histFilament, "(最近装载)"))
		if histFilament != "" {
			s.lastLoadedFilament = histFilament
			_ = st.SetMeta("last_loaded_filament", histFilament)
		}
	}
	// eWeLink 客户端在 401/402/406 后会走"refresh token 续期 → 密码重登"的恢复链，
	// 新凭据通过回调落库，重启不丢。
	s.ew.OnTokenRefresh(func(t ewelink.Tokens) {
		cfg := s.st.LoadSettings()
		cfg.EWeLink.AccessToken = t.AT
		cfg.EWeLink.RefreshToken = t.RT
		cfg.EWeLink.UserAPIKey = t.APIKey
		if !t.IssuedAt.IsZero() {
			cfg.EWeLink.TokenIssuedAt = t.IssuedAt.Unix()
		}
		_ = s.st.SaveSettings(cfg)
	})
	// 萤石同理：token 落库。萤石每次发新 token 会作废旧 token，
	// 每次重启都重新获取会让正在播放的页面黑屏；持久化后只在真正过期时才换新。
	s.ez.OnTokenRefresh(func(at string, expireAt time.Time) {
		cfg := s.st.LoadSettings()
		cfg.Ezviz.AccessToken = at
		cfg.Ezviz.TokenExpireAt = expireAt.UnixMilli()
		_ = s.st.SaveSettings(cfg)
	})
	s.Addr = listen
	// 防慢请求头与空闲连接泄漏；不设短 WriteTimeout，避免掐断最长 150s 的 AI 视觉识别 /api/monitor/test。
	s.ReadHeaderTimeout = 10 * time.Second
	s.ReadTimeout = 30 * time.Second
	s.IdleTimeout = 120 * time.Second
	mux := http.NewServeMux()
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/wecom/verify", s.verifyWeCom)
	mux.HandleFunc("/api/notify/test", s.auth(s.testNotify))
	mux.HandleFunc("/api/server-ip", s.auth(s.serverIP))
	mux.HandleFunc("/api/health", s.health)
	mux.HandleFunc("/api/bootstrap", s.bootstrap)
	mux.HandleFunc("/api/setup", s.setup)
	mux.HandleFunc("/api/login", s.login)
	mux.HandleFunc("/api/logout", s.logout)
	mux.HandleFunc("/api/me", s.auth(s.me))
	mux.HandleFunc("/api/summary", s.auth(s.summary))
	mux.HandleFunc("/api/settings", s.auth(s.settings))
	mux.HandleFunc("/api/settings/password", s.auth(s.changePassword))
	mux.HandleFunc("/api/settings/test/bambu", s.auth(s.testBambu))
	mux.HandleFunc("/api/settings/bambu/send-code", s.auth(s.bambuSendCode))
	mux.HandleFunc("/api/settings/bambu/verify-code", s.auth(s.bambuVerifyCode))
	mux.HandleFunc("/api/settings/bambu/token", s.auth(s.bambuToken))
	mux.HandleFunc("/api/settings/test/ewelink", s.auth(s.testEWeLink))
	mux.HandleFunc("/api/settings/ewelink/token", s.auth(s.ewelinkToken))
	mux.HandleFunc("/api/settings/test/ezviz", s.auth(s.testEzviz))
	mux.HandleFunc("/api/settings/test/weather", s.auth(s.weatherTest))
	mux.HandleFunc("/api/weather", s.auth(s.weatherStatus))
	mux.HandleFunc("/api/weather/search", s.auth(s.weatherSearch))
	mux.HandleFunc("/api/settings/test/wecom", s.auth(s.testWeCom))
	mux.HandleFunc("/api/ewelink/devices", s.auth(s.ewDevices))
	mux.HandleFunc("/api/ewelink/status", s.auth(s.ewStatus))
	mux.HandleFunc("/api/ewelink/switch", s.auth(s.ewSwitch))
	mux.HandleFunc("/api/desk", s.authDesk(s.desk))
	mux.HandleFunc("/api/pomodoro", s.authDesk(s.pomodoroStatus))
	mux.HandleFunc("/api/pomodoro/action", s.authDesk(s.pomodoroActionHandler))
	mux.HandleFunc("/api/machine", s.auth(s.machine))
	mux.HandleFunc("/api/actuators/", s.authDesk(s.actuator))
	mux.HandleFunc("/api/camera", s.authDesk(s.camera))
	mux.HandleFunc("/api/camera/a1.jpeg", s.authDesk(s.cameraA1))
	mux.HandleFunc("/api/monitor/last", s.auth(s.monitorLastHandler))
	mux.HandleFunc("/api/monitor/test", s.auth(s.monitorTestHandler))
	mux.HandleFunc("/api/air", s.airAuth(s.air))
	mux.HandleFunc("/api/ingest/air", s.ingestAir)
	mux.Handle("/", s.static())
	s.Handler = withLog(mux)
	s.applyIntegrations()
	s.wg.Add(2)
	go s.automate()
	go s.printMonitorLoop()
	return s, nil
}

func (s *Server) serverCtx() context.Context {
	if s.ctx != nil {
		return s.ctx
	}
	return context.Background()
}

func (s *Server) stopped() bool {
	if s.stopCh == nil {
		return false
	}
	select {
	case <-s.stopCh:
		return true
	default:
		return false
	}
}

func (s *Server) Close() error {
	s.closeOnce.Do(func() {
		if s.cancel != nil {
			s.cancel()
		}
		if s.stopCh != nil {
			close(s.stopCh)
		}
	})
	srvErr := s.Server.Close()
	if s.bambu != nil {
		s.bambu.Close()
	}
	if s.ew != nil {
		s.ew.Close()
	}
	s.wg.Wait()
	if s.st != nil {
		_ = s.st.Close()
	}
	return srvErr
}

func (s *Server) serverIP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, ipifyURL, nil)
	if err != nil {
		return
	}
	res, err := ipifyHTTPClient.Do(req)
	if err != nil {
		return
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, 64))
	if err != nil {
		return
	}
	ip := strings.TrimSpace(string(raw))
	if net.ParseIP(ip) != nil {
		_, _ = w.Write([]byte(ip))
	}
}

// ---- 鉴权 ----
// 页面用户走 cookie 会话；ESP32 空气探头走空气令牌；AI/桌面端走 AI 令牌。

const sessionName = "pp"

func (s *Server) sessionUser(r *http.Request) string {
	sess, err := s.sess.Get(r, sessionName)
	if err != nil {
		return ""
	}
	u, _ := sess.Values["user"].(string)
	return u
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.sessionUser(r) == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"未登录"}`))
			return
		}
		next(w, r)
	}
}

// airAuth 空气数据读取鉴权：网页会话或空气令牌（Bearer）二选一。
// 屏幕节点等设备端用空气令牌拉取曲线数据。
func (s *Server) airAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := s.st.LoadSettings()
		if cfg.Air.Token != "" && bearerToken(r) == cfg.Air.Token {
			next(w, r)
			return
		}
		s.auth(next)(w, r)
	}
}

func bearerToken(r *http.Request) string {
	return strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
}

// authAny：会话或 AI 令牌任一通过。收集箱图片在浏览器 <img> 里用会话，
// AI 打包结果里的图片 URL 用令牌。
func (s *Server) authAny(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.sessionUser(r) != "" || s.aiTokenOK(r) {
			next(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"未登录"}`))
	}
}

// deskTokenOK：桌面观察端（DeskBadges）专用令牌，与 AI 令牌区分。
func (s *Server) deskTokenOK(r *http.Request) bool {
	cfg := s.st.LoadSettings()
	tok := bearerToken(r)
	return cfg.Desk.Token != "" && tok == cfg.Desk.Token
}

// authDesk：桌面端数据接口鉴权——会话、AI 令牌（旧桌面客户端兼容）或 DeskBadges 令牌任一通过。
func (s *Server) authDesk(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.sessionUser(r) != "" || s.aiTokenOK(r) || s.deskTokenOK(r) {
			next(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"未登录"}`))
	}
}

func (s *Server) aiTokenOK(r *http.Request) bool {
	cfg := s.st.LoadSettings()
	tok := bearerToken(r)
	return cfg.AI.Token != "" && tok == cfg.AI.Token
}

func (s *Server) authAI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.aiTokenOK(r) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"AI 令牌无效"}`))
			return
		}
		next(w, r)
	}
}

// ---- 基础 ----

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) bootstrap(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.LoadSettings()
	title := cfg.Site.Title
	if title == "" {
		title = "PandaSpool"
	}
	hasAdmin := s.st.HasAdmin()
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ready":       hasAdmin,
		"needs_setup": !hasAdmin,
		"site":        map[string]string{"title": title},
	})
}

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title    string `json:"title"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if s.st.HasAdmin() {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"status":"ok"}`))
		return
	}
	if len(req.Password) < 6 {
		writeJSONErr(w, http.StatusBadRequest, "密码至少 6 位")
		return
	}
	user := strings.TrimSpace(req.Username)
	if user == "" {
		user = "admin"
	}
	if err := s.st.SetAdmin(user, req.Password); err != nil {
		writeJSONErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if title := strings.TrimSpace(req.Title); title != "" {
		cfg := s.st.LoadSettings()
		cfg.Site.Title = title
		_ = s.st.SaveSettings(cfg)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	user := strings.TrimSpace(body.Username)
	if user == "" {
		user = s.st.AdminUsername()
	}
	if !s.st.CheckAdmin(user, body.Password) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"用户名或密码不对"}`))
		return
	}
	sess, _ := s.sess.Get(r, sessionName)
	sess.Values["user"] = user
	if err := sess.Save(r, w); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	sess, _ := s.sess.Get(r, sessionName)
	sess.Options.MaxAge = -1
	_ = sess.Save(r, w)
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.LoadSettings()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"user":     s.sessionUser(r),
		"username": s.sessionUser(r),
		"title":    cfg.Site.Title,
	})
}

// ---- 总览 ----

func (s *Server) summary(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	st := s.bambu.Status()
	printing := s.bambu.IsPrinting()
	if fil, col := resolveLoadedFilament(s, st, printing); fil != "" {
		st["loaded_filament"] = fil
		if col != "" {
			st["loaded_filament_color"] = col
		}
	}
	out["machine"] = st
	out["printing"] = printing
	now := s.now()
	out["server_time"] = now.Unix()
	// 区分机位环境（仓内/仓外）与移动探测环境
	if sample, err := s.st.LatestMachineAir(); err == nil && sample != nil {
		out["air"] = formatAirMap(sample, now)
	} else {
		out["air"] = map[string]any{"online": false, "is_live": false, "is_stale": true}
	}
	if mobileSample, err := s.st.LatestAirByZone("mobile"); err == nil && mobileSample != nil {
		out["mobile"] = formatAirMap(mobileSample, now)
	} else {
		out["mobile"] = map[string]any{"online": false, "is_live": false, "is_stale": true}
	}
	cfg := s.st.LoadSettings()
	out["timings"] = map[string]any{
		"print_boost_minutes":  cfg.Automations.PrintBoostMinutes,
		"cold_boost_minutes":   cfg.Automations.ColdBoostMinutes,
		"notify_delay_minutes": cfg.Automations.NotifyDelayMinutes,
	}
	out["weather"] = s.wx.Status()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// ---- 设置 ----

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method == http.MethodGet {
		_ = json.NewEncoder(w).Encode(store.Redact(s.st.LoadSettings()))
		return
	}
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		writeJSONErr(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	cfg := s.st.LoadSettings()
	// 先置 nil：请求没带 actuators 时 SaveSettings 沿用现有表；显式带 [] 时清空。
	cfg.EWeLink.Actuators = nil
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSONErr(w, http.StatusBadRequest, "JSON 解析失败: "+err.Error())
		return
	}
	if err := s.st.SaveSettings(cfg); err != nil {
		writeJSONErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.applyIntegrations()
	w.Write([]byte(`{"status":"ok"}`))
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username    string `json:"username"`
		OldPassword string `json:"old_password"`
		NewPassword string `json:"new_password"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	current := s.st.AdminUsername()
	if !s.st.CheckAdmin(current, req.OldPassword) {
		http.Error(w, "原密码不对", http.StatusUnauthorized)
		return
	}
	if len(req.NewPassword) < 6 {
		http.Error(w, "新密码至少 6 位", http.StatusBadRequest)
		return
	}
	user := strings.TrimSpace(req.Username)
	if user == "" {
		user = current
	}
	if err := s.st.SetAdmin(user, req.NewPassword); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Write([]byte(`{"status":"ok"}`))
}

// ---- 拓竹 ----

func (s *Server) testBambu(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.bambu.Status())
}

func (s *Server) bambuSendCode(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if err := s.bambu.SendCode(); err != nil {
		json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "hint": "验证码已发送，去手机/邮箱查收后填入"})
}

func (s *Server) bambuVerifyCode(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var req struct {
		Code string `json:"code"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if err := s.bambu.LoginWithCode(req.Code); err != nil {
		json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
		return
	}
	s.persistBambuToken()
	json.NewEncoder(w).Encode(s.bambu.Status())
}

func (s *Server) bambuToken(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	var req struct {
		AccessToken string `json:"access_token"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if err := s.bambu.ApplyToken(req.AccessToken); err != nil {
		json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
		return
	}
	s.persistBambuToken()
	json.NewEncoder(w).Encode(s.bambu.Status())
}

func (s *Server) persistBambuToken() {
	tok := s.bambu.Token()
	if tok == "" {
		return
	}
	cfg := s.st.LoadSettings()
	if cfg.Bambu.AccessToken == tok {
		return
	}
	cfg.Bambu.AccessToken = tok
	_ = s.st.SaveSettings(cfg)
	s.invalidateSpecCache()
}

// ---- 易微联 ----

// ewErr 用非 200 状态回 JSON 错误（前端 api() 只在非 200 时抛错，
// 以前登录失败也回 200，页面就提示"登录成功"——这是"看起来成功其实没登上去"的根源）。
func (s *Server) ewErr(w http.ResponseWriter, code int, err error) {
	st := s.ew.Status()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "status": st})
}

// ewStatus 给设置页的"登录状态卡"：只读内存，不打云端。
func (s *Server) ewStatus(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	out := s.ew.Status()
	out["ok"] = true
	out["devices"] = s.ew.CachedChannels()
	json.NewEncoder(w).Encode(out)
}

// testEWeLink = "连接"：已有可用 token 就直接用，没有才按 refresh → 密码 补；然后重拉设备列表。
func (s *Server) testEWeLink(w http.ResponseWriter, r *http.Request) {
	s.ew.ResetThrottle()
	if err := s.ew.Ensure(); err != nil {
		s.ewErr(w, http.StatusBadGateway, err)
		return
	}
	devs, err := s.ew.ReloadDevices()
	if err != nil {
		s.ewErr(w, http.StatusBadGateway, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "devices": devs, "status": s.ew.Status()})
}

func (s *Server) ewelinkToken(w http.ResponseWriter, r *http.Request) {
	var req struct {
		AccessToken string `json:"access_token"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	if err := s.ew.ApplyToken(req.AccessToken); err != nil {
		s.ewErr(w, http.StatusBadRequest, err)
		return
	}
	devs, err := s.ew.ReloadDevices()
	if err != nil {
		s.ewErr(w, http.StatusBadGateway, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "devices": devs, "status": s.ew.Status()})
}

func (s *Server) persistEWeLinkTokens() {
	t := s.ew.Tokens()
	if t.AT == "" {
		return
	}
	cfg := s.st.LoadSettings()
	if cfg.EWeLink.AccessToken == t.AT && cfg.EWeLink.RefreshToken == t.RT {
		return
	}
	cfg.EWeLink.AccessToken = t.AT
	cfg.EWeLink.RefreshToken = t.RT
	cfg.EWeLink.UserAPIKey = t.APIKey
	if !t.IssuedAt.IsZero() {
		cfg.EWeLink.TokenIssuedAt = t.IssuedAt.Unix()
	}
	_ = s.st.SaveSettings(cfg)
}

// ewDevices 默认返回缓存（实时连接推送维持的最新状态）；?refresh=1 强制重拉云端。
func (s *Server) ewDevices(w http.ResponseWriter, r *http.Request) {
	var (
		devs []ewelink.Channel
		err  error
	)
	if r.URL.Query().Get("refresh") == "1" {
		devs, err = s.ew.ReloadDevices()
	} else {
		devs, err = s.ew.Devices()
	}
	if err != nil {
		s.ewErr(w, http.StatusBadGateway, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "devices": devs, "status": s.ew.Status()})
}

func (s *Server) ewSwitch(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID string `json:"id"`
		On bool   `json:"on"`
	}
	json.NewDecoder(r.Body).Decode(&req)
	start := time.Now()
	if err := s.ew.Switch(req.ID, req.On); err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		json.NewEncoder(w).Encode(map[string]any{"error": err.Error(), "status": s.ew.Status(), "ms": time.Since(start).Milliseconds()})
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "ms": time.Since(start).Milliseconds()})
}

// ---- 萤石 ----

// ---- 天气（Open-Meteo，免密钥）----

// weatherStatus 给设置页与机台页：当前地区、气温、低温阈值与模式。
func (s *Server) weatherStatus(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.LoadSettings()
	out := s.wx.Status()
	out["ok"] = true
	out["cold_threshold_c"] = cfg.Weather.ColdThresholdC
	if temp, _, err := s.wx.Current(); err == nil {
		out["temp"] = temp
		out["cold"] = temp < cfg.Weather.ColdThresholdC
	} else {
		out["cold"] = false
		if out["error"] == "" {
			out["error"] = err.Error()
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(out)
}

// weatherSearch 地区搜索（中文名可用），结果让用户点选后保存经纬度。
func (s *Server) weatherSearch(w http.ResponseWriter, r *http.Request) {
	places, err := weather.Search(r.URL.Query().Get("q"))
	if err != nil {
		writeJSONErr(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ok": true, "places": places})
}

// weatherTest 设置页"刷新气温"：跳过缓存拉一次。
func (s *Server) weatherTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cfg := s.st.LoadSettings()
	s.wx.Configure(weather.Place{Name: cfg.Weather.Name, Lat: cfg.Weather.Lat, Lon: cfg.Weather.Lon})
	temp, at, err := s.wx.Refresh()
	if err != nil {
		writeJSONErr(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"ok": true, "temp": temp, "updated_at": at.Unix(), "name": cfg.Weather.Name,
		"cold": temp < cfg.Weather.ColdThresholdC, "cold_threshold_c": cfg.Weather.ColdThresholdC,
		"hint": fmt.Sprintf("%s 当前 %.1f°C（%s）", cfg.Weather.Name, temp, map[bool]string{true: "低温模式", false: "常温模式"}[temp < cfg.Weather.ColdThresholdC]),
	})
}

func (s *Server) testEzviz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	token, err := s.ez.AccessToken()
	if err != nil {
		json.NewEncoder(w).Encode(map[string]any{"error": err.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]any{
		"ok":        true,
		"token_len": len(token),
	})
}

// ---- 产品 / 颜色 ----

// ---- 机台 / 执行器 / 摄像头 / 空气 ----

// desk 供桌面观察端（DeskClient.cs 扁平字段）与 Node B 屏幕 / 空气页（嵌套对象）轮询。
func (s *Server) desk(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.machinePayload(true))
}

const AirFreshThresholdSec = 300 // 5 分钟无采样上报判定为离线

func formatAirMap(sample map[string]any, now time.Time) map[string]any {
	airMap := map[string]any{
		"online":   false,
		"is_live":  false,
		"is_stale": true,
	}
	if sample == nil {
		return airMap
	}
	tsVal, _ := sample["ts"].(int64)
	if tsVal == 0 {
		return airMap
	}
	airMap["ts"] = tsVal
	ageSec := int64(now.Sub(time.Unix(tsVal, 0)).Seconds())
	if ageSec < 0 {
		ageSec = 0
	}
	airMap["age_sec"] = ageSec
	isOnline := ageSec <= AirFreshThresholdSec
	airMap["online"] = isOnline
	airMap["is_live"] = isOnline
	airMap["is_stale"] = !isOnline

	if data, ok := sample["data"].(map[string]any); ok {
		for k, v := range data {
			airMap[k] = v
		}
	}

	// 离线时（断电/探头拔出），清空所有瞬时测量指标，杜绝旧缓存冒充实时读数
	if !isOnline {
		delete(airMap, "chamber_t_c")
		delete(airMap, "chamber_rh")
		delete(airMap, "chamber_temp")
		delete(airMap, "chamber_humidity")
		delete(airMap, "chamber_tvoc")
		delete(airMap, "chamber_eco2")
		delete(airMap, "chamber_aqi")
		delete(airMap, "t_c")
		delete(airMap, "rh")
		delete(airMap, "temp")
		delete(airMap, "humidity")
		delete(airMap, "pm1")
		delete(airMap, "pm1_0")
		delete(airMap, "pm25")
		delete(airMap, "pm10")
		delete(airMap, "tvoc")
		delete(airMap, "eco2")
		delete(airMap, "aqi")
		delete(airMap, "presence")
	}
	return airMap
}

func asFloat64(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case float32:
		return float64(t)
	case int:
		return float64(t)
	case int64:
		return float64(t)
	case json.Number:
		f, _ := t.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(strings.TrimSpace(t), 64)
		return f
	default:
		return 0
	}
}

func asOptString(v any) any {
	if v == nil {
		return nil
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

func (s *Server) machine(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.machinePayload(false))
}

func (s *Server) machinePayload(includeFlatDesk bool) map[string]any {
	bambuStatus := s.bambu.Status()
	printing := s.bambu.IsPrinting()
	if fil, col := resolveLoadedFilament(s, bambuStatus, printing); fil != "" {
		bambuStatus["loaded_filament"] = fil
		if col != "" {
			bambuStatus["loaded_filament_color"] = col
		}
	}
	cfg := s.st.LoadSettings()

	now := s.now()
	var airMap map[string]any
	if sample, err := s.st.LatestMachineAir(); err == nil && sample != nil {
		airMap = formatAirMap(sample, now)
	} else {
		airMap = map[string]any{"online": false, "is_live": false, "is_stale": true}
	}

	var mobileMap map[string]any
	if sample, err := s.st.LatestAirByZone("mobile"); err == nil && sample != nil {
		mobileMap = formatAirMap(sample, now)
	} else {
		mobileMap = map[string]any{"online": false, "is_live": false, "is_stale": true}
	}

	// 易微联：只读内存缓存（实时连接推送维持最新状态），机台页轮询不打云端
	ewStatus := s.ew.Status()
	roleState := func(role string) *bool {
		ref := cfg.EWeLink.RoleRef(role)
		if ref == "" {
			return nil
		}
		ch, ok := s.ew.Channel(ref)
		if !ok {
			return nil
		}
		return ch.On
	}
	if on := roleState("box_always"); on != nil {
		airMap["box_always"] = *on
	}
	if on := roleState("box_print"); on != nil {
		airMap["box_print"] = *on
		airMap["exhaust"] = *on
	}
	if on := roleState("light"); on != nil {
		airMap["light"] = *on
	}
	if on := roleState("room"); on != nil {
		airMap["room"] = *on
	}
	actuators := []map[string]any{}
	for _, a := range cfg.EWeLink.Actuators {
		row := map[string]any{"id": a.ID, "name": a.Name, "icon": a.Icon, "role": a.Role, "ref": a.Ref, "on": nil, "online": false}
		if strings.TrimSpace(a.Ref) == "" {
			row["unbound"] = true
		} else if ch, ok := s.ew.Channel(a.Ref); ok {
			row["online"] = ch.Online
			row["device"] = ch.Device
			if ch.On != nil {
				row["on"] = *ch.On
			}
		} else {
			// 缓存里没有这台设备：未登录 / 已被删除 / 绑定写错
			row["missing"] = true
		}
		actuators = append(actuators, row)
	}

	ezStatus := s.ez.Status()
	ezStatus["enabled"] = cfg.Ezviz.Enabled
	ezStatus["rotation"] = cfg.Ezviz.Rotation
	ezStatus["crop"] = cfg.Ezviz.Crop

	out := map[string]any{
		"server_time": now.Unix(),
		"bambu":       bambuStatus,
		"printing":    printing,
		"air":         airMap,
		"air_ts":      airMap["ts"],
		"mobile":      mobileMap,
		"ezviz":       ezStatus,
		"actuators":   actuators,
		"ewelink":     ewStatus,
		"weather":     s.weatherInfo(cfg),
		"pomodoro":    s.pomodoroView(cfg),
		"timings": map[string]any{
			"print_boost_minutes":  cfg.Automations.PrintBoostMinutes,
			"cold_boost_minutes":   cfg.Automations.ColdBoostMinutes,
			"notify_delay_minutes": cfg.Automations.NotifyDelayMinutes,
		},
	}

	if includeFlatDesk {
		connected, _ := bambuStatus["connected"].(bool)
		remMin := asFloat64(bambuStatus["remaining"])
		eta := ""
		if printing && remMin > 0 {
			eta = now.Add(time.Duration(remMin * float64(time.Minute))).Format("15:04")
		}
		out["ok"] = true
		out["connected"] = connected
		out["gcode_state"] = asOptString(bambuStatus["gcode_state"])
		out["stage"] = asOptString(bambuStatus["stage"])
		out["progress"] = asFloat64(bambuStatus["progress"])
		out["remaining_min"] = remMin
		out["eta"] = eta
		out["job"] = bambuStatus["subtask"]
		out["subtask_name"] = bambuStatus["subtask"]
		out["nozzle_temp"] = bambuStatus["nozzle_temp"]
		out["nozzle_target"] = bambuStatus["nozzle_target"]
		out["bed_temp"] = bambuStatus["bed_temp"]
		out["bed_target"] = bambuStatus["bed_target"]
		out["layer"] = bambuStatus["layer"]
		out["total_layer"] = bambuStatus["total_layer"]
		out["chamber_light"] = bambuStatus["chamber_light"]
		out["work_light"] = bambuStatus["work_light"]
		out["print_boost_active"] = bambuStatus["print_boost_active"]
		out["loaded_filament"] = bambuStatus["loaded_filament"]
		out["pm25"] = airMap["pm25"]
		out["t_c"] = airMap["t_c"]
		out["rh"] = airMap["rh"]
		out["presence"] = airMap["presence"]
	}
	return out
}

// weatherInfo 给机台页 / 自动化用的天气摘要：气温、是否低温模式、模式说明。
func (s *Server) weatherInfo(cfg store.Settings) map[string]any {
	out := s.wx.Status()
	out["cold_threshold_c"] = cfg.Weather.ColdThresholdC
	temp, _, err := s.wx.Current()
	if err != nil {
		out["cold"] = false
		if out["error"] == "" {
			out["error"] = err.Error()
		}
		return out
	}
	out["temp"] = temp
	out["cold"] = temp < cfg.Weather.ColdThresholdC
	if out["cold"] == true {
		out["mode"] = fmt.Sprintf("室外 %.1f°C · 低温模式：打印中关闭，打印结束后开 %d 分钟", temp, cfg.Automations.ColdBoostMinutes)
	} else {
		out["mode"] = fmt.Sprintf("室外 %.1f°C · 常温模式：打印中开启，结束后延时 %d 分钟", temp, cfg.Automations.PrintBoostMinutes)
	}
	return out
}

// writeJSONErr 用非 200 状态回 JSON 错误，前端 api() 会把 error 文案直接抛出来。
func writeJSONErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"error": msg})
}

func (s *Server) actuator(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id := strings.TrimPrefix(r.URL.Path, "/api/actuators/")
	var body struct {
		On bool `json:"on"`
	}
	json.NewDecoder(r.Body).Decode(&body)

	cfg := s.st.LoadSettings()
	var ref string
	for _, a := range cfg.EWeLink.Actuators {
		if a.ID == id {
			ref = a.Ref
			break
		}
	}
	if ref == "" {
		ref = cfg.EWeLink.RoleRef(id) // 老前端按角色名调用
	}
	if ref == "" {
		writeJSONErr(w, http.StatusBadRequest, "这一路还没绑定设备，先到设置页绑定")
		return
	}
	if err := s.ew.Switch(ref, body.On); err != nil {
		writeJSONErr(w, http.StatusBadGateway, err.Error())
		return
	}
	// 手动操作算"人工覆盖"：自动化在覆盖窗口内不抢回这一路
	s.ew.MarkManual(ref)
	s.mu.Lock()
	s.lastOn[ref] = body.On
	delete(s.nextTry, ref)
	s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok"}`))
}

// a1CameraJPEG 从 A1 内置摄像头取一帧（LAN 直连 chamber-image 协议：
// 6000 端口 TLS + 80 字节鉴权块 + 16 字节帧头 + JPEG）。
func a1CameraJPEG(ip, accessCode string) ([]byte, error) {
	if h, _, err := net.SplitHostPort(ip); err == nil {
		ip = h
	}
	raw, err := net.DialTimeout("tcp", net.JoinHostPort(ip, "6000"), 5*time.Second)
	if err != nil {
		return nil, err
	}
	conn := tls.Client(raw, &tls.Config{InsecureSkipVerify: true, MinVersion: tls.VersionTLS12})
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(10 * time.Second))

	payload := make([]byte, 80)
	binary.LittleEndian.PutUint32(payload[0:4], 0x40)   // magic
	binary.LittleEndian.PutUint32(payload[4:8], 0x3000) // command
	copy(payload[16:48], "bblp")
	copy(payload[48:80], accessCode)
	if _, err := conn.Write(payload); err != nil {
		return nil, err
	}

	header := make([]byte, 16)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint32(header[0:4])
	if size == 0 || size > 10<<20 {
		return nil, fmt.Errorf("camera: invalid frame size %d", size)
	}
	jpeg := make([]byte, size)
	if _, err := io.ReadFull(conn, jpeg); err != nil {
		return nil, err
	}
	if len(jpeg) < 3 || jpeg[0] != 0xFF || jpeg[1] != 0xD8 {
		return nil, fmt.Errorf("camera: not a JPEG frame")
	}
	return jpeg, nil
}

// cameraA1 输出 A1 内置摄像头快照（需会话鉴权；仅局域网直连可达时有效）。
func (s *Server) cameraA1(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.LoadSettings()
	ip, code := strings.TrimSpace(cfg.Bambu.LanHost), cfg.Bambu.LanCode
	if ip == "" || code == "" {
		http.Error(w, "camera: LAN direct-connect not configured", http.StatusServiceUnavailable)
		return
	}
	jpeg, err := a1CameraJPEG(ip, code)
	if err != nil {
		http.Error(w, "camera: "+err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(jpeg)
}

func (s *Server) camera(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.LoadSettings()
	if !cfg.Ezviz.Enabled {
		writeJSONErr(w, http.StatusBadRequest, "萤石监控已在设置里关闭")
		return
	}
	channel := cfg.Ezviz.Channel
	if channel == "" {
		channel = "1"
	}
	// EnsureToken 遇到平台作废旧 token（10002）会自动换新一次；设备未加密时
	// 不带验证码（未加密设备带验证码会导致黑屏）。
	token, info, err := s.ez.EnsureToken(cfg.Ezviz.DeviceSerial)
	if err != nil {
		http.Error(w, err.Error(), 500)
		return
	}
	urlStr := fmt.Sprintf("ezopen://open.ys7.com/%s/%s.hd.live", cfg.Ezviz.DeviceSerial, channel)
	encrypted := info != nil && info.IsEncrypt == 1
	if (encrypted || info == nil) && cfg.Ezviz.VerifyCode != "" {
		urlStr = fmt.Sprintf("ezopen://%s@open.ys7.com/%s/%s.hd.live", cfg.Ezviz.VerifyCode, cfg.Ezviz.DeviceSerial, channel)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"accessToken": token,
		"url":         urlStr,
	})
}

func (s *Server) air(w http.ResponseWriter, r *http.Request) {
	// ?limit= 供前端曲线图取更长的时间窗（1440 ≈ 24h @ 60s 采样）
	limit := 50
	if v := r.URL.Query().Get("limit"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			limit = n
		}
	}
	if limit > 1440 {
		limit = 1440
	}
	zone := r.URL.Query().Get("zone")
	recent, err := s.st.RecentAirByZone(limit, zone)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(recent)
}

func (s *Server) ingestAir(w http.ResponseWriter, r *http.Request) {
	cfg := s.st.LoadSettings()
	tok := bearerToken(r)
	if cfg.Air.Token == "" || tok != cfg.Air.Token {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"空气令牌无效"}`))
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var payload map[string]any
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	ts := time.Now().Unix()
	if v, ok := payload["ts"].(float64); ok && v > 0 {
		if v > 1e12 {
			v /= 1000
		}
		ts = int64(v)
	}
	zone, _ := payload["zone"].(string)
	if zone == "" {
		zone = "room"
	}
	// 环境日志自洽：入库瞬间盖上打印机状态与当时装载的耗材章
	st := s.bambu.Status()
	gcode, _ := st["gcode_state"].(string)
	stage, _ := st["stage"].(string)
	printing := bambu.PrintingFromState(gcode, stage)
	payload["printing"] = printing
	if fil, colHex := resolveLoadedFilament(s, st, printing); fil != "" {
		payload["filament"] = fil
		if colHex != "" {
			payload["filament_color"] = colHex
		}
	}
	raw, _ := json.Marshal(payload)
	if err := s.st.InsertAir(ts, zone, raw); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	// 带上打印状态：空气节点据此做动态采样（打印中高频、空闲降频省激光）
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"status": "ok", "printing": printing})
}

// ---- 云端耗材目录缓存（ingest 每 30~300 秒一次，不能每条样本都打拓竹 API）----

func (s *Server) invalidateSpecCache() {
	s.specCacheMu.Lock()
	s.specCacheList = nil
	s.specCacheAt = time.Time{}
	s.specFailAt = time.Time{}
	s.specCacheMu.Unlock()
}

func (s *Server) cloudSpecsCached() ([]bambu.CloudFilament, error) {
	s.specCacheMu.Lock()
	defer s.specCacheMu.Unlock()
	if s.specCacheList != nil && time.Since(s.specCacheAt) < 10*time.Minute {
		return s.specCacheList, nil
	}
	if !s.specFailAt.IsZero() && time.Since(s.specFailAt) < 2*time.Minute {
		if s.specCacheList != nil && time.Since(s.specCacheAt) < time.Hour {
			return s.specCacheList, nil
		}
		return nil, fmt.Errorf("bambu cloud catalog fetch throttled after recent error")
	}
	ad, err := s.cloudAdapter()
	if err != nil {
		return nil, err
	}
	list, err := ad.ListFilaments()
	if err != nil {
		s.specFailAt = time.Now()
		if s.specCacheList != nil && time.Since(s.specCacheAt) < time.Hour {
			return s.specCacheList, nil
		}
		return nil, err
	}
	s.specCacheList, s.specCacheAt, s.specFailAt = list, time.Now(), time.Time{}
	return list, nil
}

// cloudAdapter 用设置里的拓竹云凭据建一个云端客户端（没登录就明确报错）。
func (s *Server) cloudAdapter() (*bambu.CloudAdapter, error) {
	cfg := s.st.LoadSettings()
	if cfg.Bambu.AccessToken == "" {
		return nil, fmt.Errorf("拓竹云未登录：到设置页完成验证码登录或粘贴 accessToken")
	}
	return bambu.NewCloudAdapter(cfg.Bambu.Region, cfg.Bambu.AccessToken), nil
}

// jsonError 用非 200 状态回 JSON 错误（前端 api() 只在非 200 时抛错）。
func jsonError(w http.ResponseWriter, msg string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": msg})
}

// resolveLoadedFilament 识别外部料架上装的耗材。
// 识别链：打印机广播的 tray_info_idx + tray_color → 云端目录条目（FilamentID+Color
var knownFilamentPresets = map[string]string{
	"Pf4f9842": "大简 PETG HF",
	"GFL99":    "Generic PLA",
	"GFG99":    "Generic PETG",
	"GFB99":    "Generic ABS",
	"GFU99":    "Generic TPU",
	"GFA00":    "Bambu PLA Basic",
	"GFA01":    "Bambu PLA Matte",
	"GFG00":    "Bambu PETG Basic",
	"GFG01":    "Bambu PETG Translucent",
	"GFB00":    "Bambu ABS",
	"GFU01":    "Bambu TPU 95A",
	"GFC00":    "Bambu PC",
	"GFS00":    "Bambu Support for PLA",
	"PMPE06":   "Polymaker PETG",
}

// 识别链：打印机广播的 tray_info_idx + tray_color → 本地 spools 表 → 云端目录条目 → 内置离线字典 → 打印机 tray_type。
func resolveLoadedFilament(s *Server, st map[string]any, printing bool) (string, string) {
	var tn string
	switch v := st["tray_now"].(type) {
	case string:
		tn = strings.TrimSpace(v)
	case float64:
		tn = strconv.Itoa(int(v))
	case int:
		tn = strconv.Itoa(v)
	}
	if tn == "" || tn == "255" {
		return "", ""
	}

	var tray map[string]any
	if tn == "254" {
		tray, _ = st["vt_tray"].(map[string]any)
	} else {
		// AMS / BMCU 槽位 (0..15)
		if idxVal, err := strconv.Atoi(tn); err == nil && idxVal >= 0 && idxVal < 16 {
			if amsRoot, ok := st["ams"].(map[string]any); ok {
				if amsArr, ok := amsRoot["ams"].([]any); ok && len(amsArr) > (idxVal/4) {
					if amsUnit, ok := amsArr[idxVal/4].(map[string]any); ok {
						if trays, ok := amsUnit["tray"].([]any); ok && (idxVal%4) < len(trays) {
							tray, _ = trays[idxVal%4].(map[string]any)
						}
					}
				}
			}
		}
		if tray == nil {
			tray, _ = st["vt_tray"].(map[string]any)
		}
	}
	if tray == nil {
		return "", ""
	}
	btype, _ := tray["tray_type"].(string)
	btype = strings.TrimSpace(btype)
	col, _ := tray["tray_color"].(string)
	col = strings.TrimPrefix(strings.TrimSpace(col), "#")
	idx, _ := tray["tray_info_idx"].(string)
	idx = strings.TrimSpace(idx)
	colHex := ""
	if len(col) >= 6 {
		colHex = "#" + strings.ToUpper(col[:6])
	}
	if len(col) >= 6 && isPlaceholderGrayHex(col[:6]) && tn == "254" && !printing {
		return "", "" // 闲置 + 占位灰 = 拓竹没在报真实耗材
	}
	label := ""
	if idx != "" {
		// 1. 优先查本地 spools 表（离线自愈，不依赖拓竹云 Token 有效性）
		var spVendor, spName string
		colLen := len(col)
		if colLen > 6 {
			colLen = 6
		}
		if colLen > 0 {
			_ = s.st.DB.QueryRow(`SELECT bambu_vendor, bambu_filament_name FROM spools WHERE bambu_filament_id = ? AND UPPER(SUBSTR(color_hex,1,6)) = UPPER(?) LIMIT 1`, idx, col[:colLen]).Scan(&spVendor, &spName)
		}
		if spVendor == "" {
			_ = s.st.DB.QueryRow(`SELECT bambu_vendor, bambu_filament_name FROM spools WHERE bambu_filament_id = ? LIMIT 1`, idx).Scan(&spVendor, &spName)
		}
		if spVendor != "" {
			if spName != "" && strings.Contains(strings.ToUpper(spName), strings.ToUpper(btype)) {
				label = strings.TrimSpace(spVendor + " " + spName)
			} else {
				label = strings.TrimSpace(spVendor + " " + btype)
			}
		}

		// 2. 本地未命中时再查云端目录
		if label == "" {
			if specs, err := s.cloudSpecsCached(); err == nil {
				var byIdx, byIdxColor *bambu.CloudFilament
				for i := range specs {
					f := &specs[i]
					if !strings.EqualFold(strings.TrimSpace(f.FilamentID), idx) {
						continue
					}
					if byIdx == nil {
						byIdx = f
					}
					fc := strings.ToUpper(strings.TrimPrefix(strings.TrimSpace(f.Color), "#"))
					if len(fc) >= 6 && len(col) >= 6 && fc[:6] == strings.ToUpper(col[:6]) {
						byIdxColor = f
						break
					}
				}
				hit := byIdxColor
				if hit == nil {
					hit = byIdx
				}
				if hit != nil {
					vendor := strings.TrimSpace(hit.FilamentVendor)
					var pBrand string
					_ = s.st.DB.QueryRow(`SELECT brand FROM products WHERE bambu_preset_id = ?`,
						strconv.FormatInt(hit.ID, 10)).Scan(&pBrand)
					if strings.TrimSpace(pBrand) != "" {
						vendor = strings.TrimSpace(pBrand)
					}
					label = strings.TrimSpace(vendor + " " + btype)
				}
			}
		}

		// 3. 兜底查内置常见耗材字典（100% 离线自愈）
		if label == "" {
			if staticName, ok := knownFilamentPresets[idx]; ok {
				label = staticName
			}
		}
	}
	if label == "" {
		sub, _ := tray["tray_sub_brands"].(string)
		label = strings.TrimSpace(strings.TrimSpace(sub) + " " + btype)
	}
	if label == "" && btype != "" {
		label = btype
	}
	if label != "" {
		if s != nil {
			s.setLastLoadedFilament(label)
		}
		return label, colHex
	}
	// 空闲期拓竹广播占位灰时，沿用最近一次已知装载耗材（带标注）
	if !printing && s != nil {
		if last := s.getLastLoadedFilament(); last != "" {
			return last + " (最近装载)", ""
		}
	}
	return "", ""
}

func (s *Server) setLastLoadedFilament(name string) {
	s.lastLoadedMu.Lock()
	s.lastLoadedFilament = name
	s.lastLoadedMu.Unlock()
	_ = s.st.SetMeta("last_loaded_filament", name)
}

func (s *Server) getLastLoadedFilament() string {
	s.lastLoadedMu.RLock()
	defer s.lastLoadedMu.RUnlock()
	return s.lastLoadedFilament
}

// isPlaceholderGrayHex 判断是否拓竹的占位灰（#A0A0A0 一类的中性灰）。
func isPlaceholderGrayHex(hex string) bool {
	if len(hex) != 6 {
		return false
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return false
	}
	r, g, b := int(v>>16)&0xff, int(v>>8)&0xff, int(v)&0xff
	return abs(r-g) < 14 && abs(g-b) < 14 && r >= 135 && r <= 190
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// ---- 通知 ----

// weComAccessToken 校验企业微信凭证并取 access_token；配置缺失或凭证无效都返回错误。
func (s *Server) weComAccessToken(cfg store.Settings) (string, error) {
	corp, secret := cfg.Automations.WeComCorpID, cfg.Automations.WeComSecret
	if corp == "" || secret == "" {
		return "", fmt.Errorf("企业ID或应用Secret还没填")
	}
	res, err := wecomHTTPClient.Get(fmt.Sprintf("%s/cgi-bin/gettoken?corpid=%s&corpsecret=%s", wecomBaseURL, url.QueryEscape(corp), url.QueryEscape(secret)))
	if err != nil {
		return "", fmt.Errorf("连不上企业微信: %v", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var parsed struct {
		AccessToken string `json:"access_token"`
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
	}
	_ = json.Unmarshal(raw, &parsed)
	if parsed.AccessToken == "" {
		hint := ""
		if parsed.ErrCode == 40001 {
			hint = "（Secret 或企业ID不正确，可能已在后台重置；请到企业微信管理后台重新查看 Secret 并粘贴保存。IP 白名单问题报 60020，与本错误无关）"
		} else if parsed.ErrCode == 60020 {
			hint = "（本服务器 IP 未加入企业微信应用的「企业可信IP」白名单）"
		}
		return "", fmt.Errorf("企业微信凭证无效(%d): %s%s", parsed.ErrCode, parsed.ErrMsg, hint)
	}
	return parsed.AccessToken, nil
}

// testWeCom 只验证凭证，不发消息。保存通知设置后用它给出明确反馈。
func (s *Server) testWeCom(w http.ResponseWriter, r *http.Request) {
	if _, err := s.weComAccessToken(s.st.LoadSettings()); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"ok":true,"hint":"企业微信凭证验证通过"}`))
}

func (s *Server) testNotify(w http.ResponseWriter, r *http.Request) {
	// 先同步验证凭证：配置坏了当场报错，按钮立刻能看到原因。
	if _, err := s.weComAccessToken(s.st.LoadSettings()); err != nil {
		jsonError(w, err.Error(), http.StatusBadRequest)
		return
	}
	st := s.bambu.Status()
	if st["gcode_state"] == nil {
		st["gcode_state"] = "TEST_RUNNING"
		st["layer"] = 99
		st["total_layer"] = 100
	}

	go s.sendWebhookNotification("🔧 PandaSpool 连通性测试", st)
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte(`{"status":"ok"}`))
}

// ---- 其它 ----

func (s *Server) static() http.HandlerFunc {
	dir, _ := fs.Sub(web.FS, "dist")
	fileServer := http.FileServer(http.FS(dir))
	return func(w http.ResponseWriter, r *http.Request) {
		// index.html 不缓存：缓存号 ?v=N 升级后浏览器立刻拿到新引用。
		if r.URL.Path == "/" || r.URL.Path == "/index.html" {
			w.Header().Set("Cache-Control", "no-cache")
		}
		fileServer.ServeHTTP(w, r)
	}
}

func (s *Server) applyIntegrations() {
	cfg := s.st.LoadSettings()
	s.invalidateSpecCache()
	s.bambu.Configure(cfg.Bambu.Region, cfg.Bambu.Account, cfg.Bambu.Password, cfg.Bambu.PrinterSN, cfg.Bambu.AccessToken)
	s.bambu.ConfigureLAN(cfg.Bambu.LanHost, cfg.Bambu.LanCode, cfg.Bambu.PrinterSN)
	s.bambu.SetBoostMinutes(cfg.Automations.PrintBoostMinutes)
	s.bambu.Reconnect()
	s.persistBambuToken()
	s.ew.Configure(ewelink.Config{
		Region:        cfg.EWeLink.Region,
		Account:       cfg.EWeLink.Account,
		Password:      cfg.EWeLink.Password,
		AppID:         cfg.EWeLink.AppID,
		AppSecret:     cfg.EWeLink.AppSecret,
		AccessToken:   cfg.EWeLink.AccessToken,
		RefreshToken:  cfg.EWeLink.RefreshToken,
		UserAPIKey:    cfg.EWeLink.UserAPIKey,
		TokenIssuedAt: cfg.EWeLink.TokenIssuedAt,
	})
	s.ez.Configure(cfg.Ezviz.AppKey, cfg.Ezviz.AppSecret)
	s.wx.Configure(weather.Place{Name: cfg.Weather.Name, Lat: cfg.Weather.Lat, Lon: cfg.Weather.Lon})
	s.ez.SetSeed(cfg.Ezviz.AccessToken, time.UnixMilli(cfg.Ezviz.TokenExpireAt))
}

// dailyAirPrune 每天一次清理超过两年的原始空气样本（空间护栏：单节点约
// 40MB/年，2 年滚动上限让库永不无限膨胀；两年内的细节曲线全部保留）。
func (s *Server) dailyAirPrune() {
	now := s.now()
	today := pomoTodayAt(now)
	if s.lastAirPrune == today {
		return
	}
	s.lastAirPrune = today
	cutoff := now.AddDate(-2, 0, 0).Unix()
	if res, err := s.st.DB.Exec(`DELETE FROM air_samples WHERE ts < ?`, cutoff); err == nil {
		if n, _ := res.RowsAffected(); n > 0 {
			log.Printf("空气日志维护: 清理 %d 条超过两年的样本", n)
		}
	}
}

// latestPresence 读最近一条空气样本的"有人"标志（LD2410C 上报）。
// 样本超过 maxAge（节点离线）视为不可信，返回 ok=false 让调用方回退到打印状态逻辑。
func (s *Server) latestPresence(maxAge time.Duration) (present, ok bool) {
	sample, err := s.st.LatestMachineAir()
	if err != nil || sample == nil {
		return false, false
	}
	ts, _ := sample["ts"].(int64)
	if ts == 0 || s.now().Sub(time.Unix(ts, 0)) > maxAge {
		return false, false
	}
	data, _ := sample["data"].(map[string]any)
	p, _ := data["presence"].(bool)
	return p, true
}

// automate 每 10 秒巡检一次。开关指令只在"设备真实状态 ≠ 目标状态"时才下发
// （状态来自实时连接推送，稳态下零云端调用）；失败按 30s→10min 退避；
// 用户刚手动改过的通道在覆盖窗口内不接管。每小时做一次 token 维护（链式续期）。
func (s *Server) automate() {
	defer s.wg.Done()
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.safeAutomateStep()
		}
	}
}

func (s *Server) safeAutomateStep() {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("[automate] panic recovered: %v", r)
		}
	}()
	if s.stopped() {
		return
	}
	s.automateStep()
}

func (s *Server) automateStep() {
	s.tickNotifications()
	s.dailyAirPrune()
	s.pomodoroTick()
	if time.Since(s.lastMaintain) > time.Hour {
		s.lastMaintain = time.Now()
		if err := s.ew.Maintain(); err != nil {
			log.Printf("ewelink token 维护: %v", err)
		}
	}
	cfg := s.st.LoadSettings()
	ew := cfg.EWeLink
	// 酷宅不再向第三方 APPID 的实时连接推送状态：绑定过的设备每 20 秒 WS query 一次；
	// 实时连接没建立时每 60 秒走一次 REST 全量快照兜底
	s.stateTicks++
	refs := []string{}
	for _, a := range ew.Actuators {
		if a.Ref != "" {
			refs = append(refs, a.Ref)
		}
	}
	if len(refs) > 0 {
		if s.ew.Connected() {
			if s.stateTicks%2 == 0 {
				s.ew.RefreshState(refs)
			}
		} else if s.stateTicks%6 == 0 {
			_, _ = s.ew.ReloadDevices()
		}
	}
	if ref := ew.RoleRef("box_print"); ref != "" {
		on := false
		if cold, ok := s.weatherInfo(cfg)["cold"].(bool); ok && cold {
			// 低温模式（室外气温低于阈值）：打印中保持关闭（别把室内暖气抽走），
			// 打印结束后开 cold_boost_minutes 把废气排掉
			on = cfg.Automations.ColdBoostMinutes > 0 && s.bambu.FinishedWithin(cfg.Automations.ColdBoostMinutes)
		} else {
			// 仓内打印加强：有人在打印间立即开启（LD2410C 真值，开关默认开）；
			// 没人时看打印状态——打印中或打印后加强窗口内维持，冷却结束关闭。
			on = cfg.Automations.PrintBoostMinutes > 0 && s.bambu.PrintingOrBoost(cfg.Automations.PrintBoostMinutes)
			if cfg.Automations.RoomOnPresence {
				if p, ok := s.latestPresence(30 * time.Minute); ok && p {
					on = true
				}
			}
		}
		s.switchOnce(cfg, ref, on)
	}
	if ref := ew.RoleRef("box_always"); ref != "" {
		s.switchOnce(cfg, ref, cfg.Automations.BoxAlwaysOn)
	}
	if ref := ew.RoleRef("room"); cfg.Automations.RoomOnPresence && ref != "" {
		// 仓外：30 分钟内有人就开，没人就关（开关关掉则这一路只手动）
		p, ok := s.latestPresence(30 * time.Minute)
		s.switchOnce(cfg, ref, ok && p)
	}
}

func (s *Server) switchOnce(cfg store.Settings, ref string, on bool) {
	s.mu.Lock()
	prev, seen := s.lastOn[ref]
	next, hasNext := s.nextTry[ref]
	s.mu.Unlock()
	if hasNext && time.Now().Before(next) {
		return // 还在失败退避窗口里
	}
	// 人工覆盖窗口：用户刚在 App / 物理键 / 机台页手动改过，自动化先不接管
	if min := cfg.Automations.ManualOverrideMinutes; min > 0 {
		if t, ok := s.ew.ExternalChangeAt(ref); ok && time.Since(t) < time.Duration(min)*time.Minute {
			return
		}
	}
	// 以设备真实状态为准；状态未知时才退回"上次下发过就不再重复"
	if ch, ok := s.ew.Channel(ref); ok && ch.On != nil {
		if *ch.On == on {
			s.mu.Lock()
			s.lastOn[ref] = on
			s.mu.Unlock()
			return
		}
	} else if seen && prev == on {
		return
	}
	if err := s.ew.Switch(ref, on); err != nil {
		s.mu.Lock()
		s.switchFails[ref]++
		d := 30 * time.Second * time.Duration(1<<uint(min(s.switchFails[ref]-1, 5)))
		if d > 10*time.Minute {
			d = 10 * time.Minute
		}
		s.nextTry[ref] = time.Now().Add(d)
		s.mu.Unlock()
		log.Printf("automate switch %s: %v（%v 后重试）", ref, err, d)
		return
	}
	s.mu.Lock()
	s.lastOn[ref] = on
	delete(s.switchFails, ref)
	delete(s.nextTry, ref)
	s.mu.Unlock()
}

func withLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy",
			"default-src 'self'; script-src 'self' 'unsafe-inline' 'unsafe-eval' https://unpkg.com https://ezui.ys7.com; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; connect-src 'self' ws: wss: https:; worker-src 'self' blob:; media-src 'self' blob: https:; frame-ancestors 'none'; frame-src 'self' https://open.ys7.com")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %v", r.Method, r.URL.Path, time.Since(start))
	})
}

// verifyWeCom 校验企业微信回调的签名回包（echostr 解密后原样返回）。
func (s *Server) verifyWeCom(w http.ResponseWriter, r *http.Request) {
	echostr := r.URL.Query().Get("echostr")
	cfg := s.st.LoadSettings()
	aesKeyStr := cfg.Automations.WeComAESKey
	if aesKeyStr == "" || echostr == "" {
		w.Write([]byte("error"))
		return
	}

	aesKey, err := base64.StdEncoding.DecodeString(aesKeyStr + "=")
	if err != nil {
		w.Write([]byte("error"))
		return
	}

	ciphertext, err := base64.StdEncoding.DecodeString(echostr)
	if err != nil {
		ciphertext, err = base64.StdEncoding.DecodeString(strings.ReplaceAll(echostr, " ", "+"))
		if err != nil {
			w.Write([]byte("error"))
			return
		}
	}

	block, err := aes.NewCipher(aesKey)
	if err != nil {
		w.Write([]byte("error"))
		return
	}
	mode := cipher.NewCBCDecrypter(block, aesKey[:16])

	plaintext := make([]byte, len(ciphertext))
	mode.CryptBlocks(plaintext, ciphertext)

	pad := int(plaintext[len(plaintext)-1])
	if len(plaintext) < pad {
		w.Write([]byte("error"))
		return
	}
	plaintext = plaintext[:len(plaintext)-pad]

	if len(plaintext) < 20 {
		w.Write([]byte("error"))
		return
	}
	content := plaintext[16:]

	msgLen := binary.BigEndian.Uint32(content[:4])
	if len(content) < int(4+msgLen) {
		w.Write([]byte("error"))
		return
	}

	msg := content[4 : 4+msgLen]
	w.Write(msg)
}
