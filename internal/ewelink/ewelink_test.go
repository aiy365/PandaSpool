package ewelink

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestNormalizePhone(t *testing.T) {
	cases := map[string]string{
		"13800138000":    "+8613800138000",
		"+8613800138000": "+8613800138000",
		"8613800138000":  "+8613800138000",
		"138 0013 8000":  "+8613800138000",
	}
	for in, want := range cases {
		if got := normalizePhone(in); got != want {
			t.Fatalf("normalizePhone(%q)=%q want %q", in, got, want)
		}
	}
}

func TestParseRef(t *testing.T) {
	id, out, err := parseRef("1000abc")
	if err != nil || id != "1000abc" || out != nil {
		t.Fatalf("single: %s %v %v", id, out, err)
	}
	id, out, err = parseRef("1000abc:2")
	if err != nil || id != "1000abc" || out == nil || *out != 2 {
		t.Fatalf("outlet: %s %v %v", id, out, err)
	}
	if _, _, err = parseRef(""); err == nil {
		t.Fatal("empty should fail")
	}
	if _, _, err = parseRef("1000abc:x"); err == nil {
		t.Fatal("bad outlet should fail")
	}
}

func TestExpandTriple(t *testing.T) {
	item := map[string]any{
		"deviceid":     "1000aaa",
		"name":         "三联",
		"online":       true,
		"productModel": "SWITCH-3",
		"extra":        map[string]any{"uiid": 8.0},
		"params": map[string]any{
			"switches": []any{
				map[string]any{"outlet": 0.0, "switch": "on"},
				map[string]any{"outlet": 1.0, "switch": "off"},
				map[string]any{"outlet": 2.0, "switch": "on"},
			},
		},
		"tags": map[string]any{
			"ck_channel_name": map[string]any{"0": "仓内长开", "1": "打印加强", "2": "车间"},
		},
	}
	got := expandDevice(item)
	if len(got) != 3 {
		t.Fatalf("want 3 channels, got %d", len(got))
	}
	if got[0].ID != "1000aaa:0" || got[0].Name != "三联 · 通道1 仓内长开" {
		t.Fatalf("ch0 %+v", got[0])
	}
	if got[1].On == nil || *got[1].On {
		t.Fatalf("ch1 should be off")
	}
	if got[2].Device != "三联" || got[2].Channels != 3 {
		t.Fatalf("ch2 device/channels: %+v", got[2])
	}
}

func TestLoginErrHint(t *testing.T) {
	s := loginErr(407, "", "")
	if !strings.Contains(s, "APPID") {
		t.Fatalf("hint: %s", s)
	}
}

func TestHostForChina(t *testing.T) {
	for _, in := range []string{"", "cn", "CN", "中国", "china"} {
		if got := hostFor(in); got != "https://cn-apia.coolkit.cn" {
			t.Fatalf("hostFor(%q)=%s", in, got)
		}
	}
	if dispatchFor("cn") != "https://cn-dispa.coolkit.cn/dispatch/app" || dispatchFor("eu") != "https://eu-dispa.coolkit.cc/dispatch/app" {
		t.Fatal("dispatch host mapping")
	}
}

func TestMD5Hex(t *testing.T) {
	if md5Hex("abc") != "900150983cd24fb0d6963f7d28e17f72" {
		t.Fatal(md5Hex("abc"))
	}
}

func TestAPIErrorAuth(t *testing.T) {
	for _, code := range []int{401, 402, 406} {
		if !(&APIError{Code: code}).Auth() {
			t.Fatalf("%d should be auth", code)
		}
	}
	for _, code := range []int{407, 503, 504, 4002} {
		if (&APIError{Code: code}).Auth() {
			t.Fatalf("%d should not be auth", code)
		}
	}
	s := (&APIError{Code: 503}).Error()
	if !strings.Contains(s, "离线") || !strings.Contains(s, "503") {
		t.Fatalf("503 文案: %s", s)
	}
}

// newTestClient 把客户端指到本地测试服务器，并预置一对 token。
func newTestClient(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	c := New()
	c.mu.Lock()
	c.host = srv.URL
	c.region = "cn"
	c.cfg = Config{Region: "cn", Account: "13800138000", Password: "pw", AppID: DefaultAppID, AppSecret: DefaultAppSecret}
	c.token, c.rt, c.apiKey = "dead-at", "rt-1", "user-key"
	c.issuedAt = time.Now()
	c.mu.Unlock()
	return c
}

func TestRefreshTokenChain(t *testing.T) {
	var body map[string]any
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/user/refresh" {
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = w.Write([]byte(`{"error":0,"data":{"at":"at-2","rt":"rt-2"}}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv)
	var got Tokens
	c.OnTokenRefresh(func(tk Tokens) { got = tk })
	if err := c.refreshToken(); err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer rt-1" || body["rt"] != "rt-1" {
		t.Fatalf("refresh 请求不对: auth=%q body=%v", auth, body)
	}
	tk := c.Tokens()
	if tk.AT != "at-2" || tk.RT != "rt-2" || tk.APIKey != "user-key" {
		t.Fatalf("token 未更新: %+v", tk)
	}
	if got.AT != "at-2" || got.RT != "rt-2" {
		t.Fatalf("回调未收到新凭据: %+v", got)
	}
}

// 402 → 用 refresh token 续期（不重登）→ 原请求重试成功。
func TestRecoverOn402UsesRefreshNotLogin(t *testing.T) {
	var refreshes, logins, things int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/user/login":
			atomic.AddInt32(&logins, 1)
			_, _ = w.Write([]byte(`{"error":407,"msg":"appid is unauthorized"}`))
		case "/v2/user/refresh":
			atomic.AddInt32(&refreshes, 1)
			_, _ = w.Write([]byte(`{"error":0,"data":{"at":"at-2","rt":"rt-2"}}`))
		case "/v2/device/thing":
			atomic.AddInt32(&things, 1)
			if r.Header.Get("Authorization") == "Bearer dead-at" {
				_, _ = w.Write([]byte(`{"error":402,"msg":"access token expired","data":{}}`))
				return
			}
			_, _ = w.Write([]byte(`{"error":0,"data":{"thingList":[{"itemType":1,"itemData":{"deviceid":"1000aaa","name":"插座","online":true,"params":{"switch":"on"}}}]}}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := newTestClient(t, srv)
	devs, err := c.ReloadDevices()
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].Name != "插座" {
		t.Fatalf("devices: %+v", devs)
	}
	if refreshes != 1 || logins != 0 || things != 2 {
		t.Fatalf("refresh=%d login=%d things=%d", refreshes, logins, things)
	}
	if c.Tokens().AT != "at-2" {
		t.Fatalf("token should be renewed: %+v", c.Tokens())
	}
	if c.Status()["error"] != "" {
		t.Fatalf("错误应被清除: %v", c.Status())
	}
}

// refresh 失败 → 退回密码登录 → 原请求重试成功。
func TestRecoverFallsBackToPasswordLogin(t *testing.T) {
	var refreshes, logins int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/user/refresh":
			atomic.AddInt32(&refreshes, 1)
			_, _ = w.Write([]byte(`{"error":401,"msg":"cannot found access token info","data":{}}`))
		case "/v2/user/login":
			atomic.AddInt32(&logins, 1)
			_, _ = w.Write([]byte(`{"error":0,"data":{"at":"at-3","rt":"rt-3","region":"cn","apikey":"k1","user":{"apikey":"k2"}}}`))
		case "/v2/device/thing/status":
			if r.Header.Get("Authorization") == "Bearer at-3" {
				_, _ = w.Write([]byte(`{"error":0,"data":{}}`))
				return
			}
			_, _ = w.Write([]byte(`{"error":402,"msg":"access token expired","data":{}}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	c := newTestClient(t, srv)
	// 没有 WebSocket 连接 → Switch 走 REST → 402 → recover → refresh 失败 → 密码登录 → 重试
	if err := c.Switch("1000aaa:1", true); err != nil {
		t.Fatal(err)
	}
	if refreshes != 1 || logins != 1 {
		t.Fatalf("refresh=%d login=%d", refreshes, logins)
	}
	tk := c.Tokens()
	if tk.AT != "at-3" || tk.APIKey != "k2" {
		t.Fatalf("login 后凭据不对: %+v", tk)
	}
}

// 没有密码、只有过期 token：旧版本会把旧 token 当"登录成功"无限 402；现在必须报错或靠 refresh。
func TestLoginWithoutPasswordDoesNotReuseDeadToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"error":401,"msg":"cannot found access token info","data":{}}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv)
	c.mu.Lock()
	c.cfg.Password = ""
	c.mu.Unlock()
	err := c.Login()
	if err == nil {
		t.Fatal("应该报错，而不是把旧 token 当成功")
	}
	if !strings.Contains(err.Error(), "续期失败(401)") {
		t.Fatalf("应明确是续期失败: %v", err)
	}
	// 这次 refreshToken 失败不经过 recover，错误由调用方展示；recover 路径会写 Status
	c.recover("dead-at")
	if c.Status()["error"] == "" {
		t.Fatal("恢复失败应写入 Status 供界面显示")
	}
}

func TestMaintainRefreshesOnlyWhenOld(t *testing.T) {
	var refreshes int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/user/refresh" {
			atomic.AddInt32(&refreshes, 1)
			_, _ = w.Write([]byte(`{"error":0,"data":{"at":"at-2","rt":"rt-2"}}`))
		}
	}))
	defer srv.Close()
	c := newTestClient(t, srv)
	if err := c.Maintain(); err != nil {
		t.Fatal(err)
	}
	if refreshes != 0 {
		t.Fatalf("刚签发的 token 不该续期: %d", refreshes)
	}
	c.mu.Lock()
	c.issuedAt = time.Now().Add(-25 * 24 * time.Hour)
	c.mu.Unlock()
	if err := c.Maintain(); err != nil {
		t.Fatal(err)
	}
	if refreshes != 1 {
		t.Fatalf("超过 20 天应该续期: %d", refreshes)
	}
}

func TestConfigureKeepsNewerInMemoryToken(t *testing.T) {
	c := New()
	c.Configure(Config{Region: "cn", Account: "a", Password: "p", AccessToken: "old-at", RefreshToken: "old-rt"})
	c.mu.Lock()
	c.token = "new-at"
	c.mu.Unlock()
	// 同一账号再次保存设置：不能把刚续期的 token 回滚成库里的旧值
	c.Configure(Config{Region: "cn", Account: "a", Password: "p", AccessToken: "old-at", RefreshToken: "old-rt"})
	if c.Tokens().AT != "new-at" {
		t.Fatalf("内存里的新 token 被回滚: %+v", c.Tokens())
	}
	// 改了密码：必须作废旧 token
	c.Configure(Config{Region: "cn", Account: "a", Password: "p2", AccessToken: "old-at", RefreshToken: "old-rt"})
	if c.Tokens().AT != "" {
		t.Fatalf("改密码后旧 token 应作废: %+v", c.Tokens())
	}
}

// 恢复链失败后 5 分钟内不再打酷宅（密码错时反复登录会被封 IP）。
func TestRecoverThrottlesAfterFailure(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{"error":10014,"msg":"account or password error!"}`))
	}))
	defer srv.Close()
	c := newTestClient(t, srv)
	c.mu.Lock()
	c.rt = "" // 没有 rt，直接走密码登录
	c.mu.Unlock()
	first := c.recover("dead-at")
	if first == nil {
		t.Fatal("第一次应失败")
	}
	n := atomic.LoadInt32(&hits)
	if n == 0 {
		t.Fatal("第一次应该真的尝试过登录")
	}
	for i := 0; i < 5; i++ {
		if err := c.recover("dead-at"); err == nil || err.Error() != first.Error() {
			t.Fatalf("5 分钟内应直接返回同一个错误: %v", err)
		}
	}
	if atomic.LoadInt32(&hits) != n {
		t.Fatalf("5 分钟内不应再打酷宅: hits %d -> %d", n, atomic.LoadInt32(&hits))
	}
	// 改密码后节流解除
	c.Configure(Config{Region: "cn", Account: "13800138000", Password: "newpw", AppID: DefaultAppID, AppSecret: DefaultAppSecret})
	c.mu.Lock()
	c.host = srv.URL
	c.mu.Unlock()
	_ = c.recover("")
	if atomic.LoadInt32(&hits) <= n {
		t.Fatal("改密码后应立刻重试")
	}
}

// 多个 APPID 轮询时，报错要反映"最有信息量"的那个（10014 密码错），而不是最后一个 APPID 的 407。
func TestLoginReportsMostInformativeError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Header.Get("X-CK-Appid") {
		case "R8Oq3y0eSZSYdKccHlrQzT1ACCOUT9Gv":
			_, _ = w.Write([]byte(`{"error":10014,"msg":"account or password error!"}`))
		default:
			_, _ = w.Write([]byte(`{"error":407,"msg":"appid is unauthorized!"}`))
		}
	}))
	defer srv.Close()
	c := newTestClient(t, srv)
	err := c.Login()
	if err == nil || codeOf(err) != 10014 {
		t.Fatalf("应报 10014 密码错，而不是 407: %v", err)
	}
	if !strings.Contains(err.Error(), "密码") {
		t.Fatalf("文案应提示重输密码: %v", err)
	}
}

func TestHandleWSMsg(t *testing.T) {
	c := New()
	item := map[string]any{
		"deviceid": "1000aaa", "name": "三联", "online": true,
		"extra": map[string]any{"uiid": 8.0},
		"params": map[string]any{"switches": []any{
			map[string]any{"outlet": 0.0, "switch": "off"},
			map[string]any{"outlet": 1.0, "switch": "off"},
			map[string]any{"outlet": 2.0, "switch": "off"},
		}},
	}
	c.mergeParams("1000aaa", item["params"].(map[string]any), false)
	c.mu.Lock()
	c.devices["1000aaa"]["name"] = "三联"
	c.devices["1000aaa"]["extra"] = item["extra"]
	c.devices["1000aaa"]["online"] = true
	c.mu.Unlock()

	// 设备推送：通道 1 开了 → 不是本系统发的 → 记为外部变化
	on := map[string]any{"switches": []any{
		map[string]any{"outlet": 0.0, "switch": "on"},
		map[string]any{"outlet": 1.0, "switch": "off"},
		map[string]any{"outlet": 2.0, "switch": "off"},
	}}
	raw, _ := json.Marshal(on)
	c.handleWS(wsMsg{Action: "update", DeviceID: "1000aaa", Params: raw})
	ch, ok := c.Channel("1000aaa:0")
	if !ok || ch.On == nil || !*ch.On {
		t.Fatalf("推送应合并进缓存: %+v", ch)
	}
	if _, ok := c.ExternalChangeAt("1000aaa:0"); !ok {
		t.Fatal("应记为外部变化")
	}
	// 本系统刚下发过的回执推送：不算外部
	c.mu.Lock()
	c.extChange = map[string]time.Time{}
	c.selfPend["1000aaa"] = time.Now()
	c.mu.Unlock()
	off := map[string]any{"switches": []any{
		map[string]any{"outlet": 0.0, "switch": "off"},
		map[string]any{"outlet": 1.0, "switch": "off"},
		map[string]any{"outlet": 2.0, "switch": "off"},
	}}
	raw, _ = json.Marshal(off)
	c.handleWS(wsMsg{Action: "update", DeviceID: "1000aaa", Params: raw})
	if _, ok := c.ExternalChangeAt("1000aaa:0"); ok {
		t.Fatal("自己下发的回执不应记为外部变化")
	}
	// 上下线
	raw, _ = json.Marshal(map[string]any{"online": false})
	c.handleWS(wsMsg{Action: "sysmsg", DeviceID: "1000aaa", Params: raw})
	if ch, _ := c.Channel("1000aaa:1"); ch.Online {
		t.Fatal("sysmsg 应把设备标为离线")
	}
	// 多联设备绑定没带通道号：按通道 1 解析（界面会提示改绑）
	if ch, ok := c.Channel("1000aaa"); !ok || ch.Outlet == nil || *ch.Outlet != 0 {
		t.Fatalf("无通道号的绑定应解析到通道 1: %+v", ch)
	}
	// 回执投递给等待者
	ch2 := make(chan wsResp, 1)
	c.ws.mu.Lock()
	c.ws.waiters["seq-1"] = ch2
	c.ws.mu.Unlock()
	c.handleWS(wsMsg{Sequence: "seq-1", Error: 503})
	if r := <-ch2; r.Error != 503 {
		t.Fatalf("回执应带给等待者: %+v", r)
	}
}

func TestWsBackoffSequence(t *testing.T) {
	want := []time.Duration{15 * time.Second, 30 * time.Second, time.Minute, 2 * time.Minute, 4 * time.Minute, 8 * time.Minute, 16 * time.Minute, 32 * time.Minute, 64 * time.Minute, 64 * time.Minute}
	for i, w := range want {
		if got := wsBackoff(i + 1); got != w {
			t.Fatalf("fails=%d: got %v want %v", i+1, got, w)
		}
	}
}

func TestWsMsgParams(t *testing.T) {
	m := wsMsg{Params: json.RawMessage(`{"switch":"on"}`)}
	if p := m.params(); p["switch"] != "on" {
		t.Fatalf("object params: %v", p)
	}
	m = wsMsg{Params: json.RawMessage(`[]`)}
	if p := m.params(); p != nil {
		t.Fatalf("array params should be nil: %v", p)
	}
}

func TestEnsureNoDeadlockWhenEnsureAPIKeyHits401(t *testing.T) {
	var logins, profiles int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/user/login":
			n := atomic.AddInt32(&logins, 1)
			if n == 1 {
				// 首次登录未返回 apikey，迫使 Ensure() 接着调 ensureAPIKey() -> /v2/user/profile
				_, _ = w.Write([]byte(`{"error":0,"data":{"at":"at-1","rt":"rt-1","region":"cn"}}`))
				return
			}
			_, _ = w.Write([]byte(`{"error":0,"data":{"at":"at-2","rt":"rt-2","region":"cn","user":{"apikey":"uk-2"}}}`))
		case "/v2/user/refresh":
			_, _ = w.Write([]byte(`{"error":0,"data":{"at":"at-2","rt":"rt-2"}}`))
		case "/v2/user/profile":
			p := atomic.AddInt32(&profiles, 1)
			if p == 1 {
				_, _ = w.Write([]byte(`{"error":401,"msg":"token kicked"}`))
				return
			}
			_, _ = w.Write([]byte(`{"error":0,"data":{"region":"cn","user":{"apikey":"uk-2"}}}`))
		default:
			t.Fatalf("unexpected path %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	c := New()
	defer c.Close()
	c.mu.Lock()
	c.host = srv.URL
	c.region = "cn"
	c.cfg = Config{Region: "cn", Account: "13800138000", Password: "pw", AppID: DefaultAppID, AppSecret: DefaultAppSecret}
	c.mu.Unlock()

	done := make(chan error, 1)
	go func() { done <- c.Ensure() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Ensure failed: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Ensure deadlocked on recoverMu during ensureAPIKey 401")
	}
	if tk := c.Tokens(); tk.AT != "at-2" || tk.APIKey != "uk-2" {
		t.Fatalf("unexpected tokens: %+v", tk)
	}
}

func TestEnsureRespectsThrottleAndResetThrottle(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte(`{"error":10014,"msg":"account or password error!"}`))
	}))
	defer srv.Close()

	c := New()
	defer c.Close()
	c.mu.Lock()
	c.host = srv.URL
	c.region = "cn"
	c.cfg = Config{Region: "cn", Account: "13800138000", Password: "badpw", AppID: DefaultAppID, AppSecret: DefaultAppSecret}
	c.mu.Unlock()

	if err := c.Ensure(); err == nil {
		t.Fatal("first Ensure should fail")
	}
	firstHits := atomic.LoadInt32(&hits)
	for i := 0; i < 4; i++ {
		if err := c.Ensure(); err == nil {
			t.Fatal("subsequent Ensure should still fail")
		}
	}
	if atomic.LoadInt32(&hits) != firstHits {
		t.Fatalf("Ensure must not hit CoolKit while throttled/blocked: %d -> %d", firstHits, atomic.LoadInt32(&hits))
	}
	c.ResetThrottle()
	_ = c.Ensure()
	if atomic.LoadInt32(&hits) <= firstHits {
		t.Fatal("ResetThrottle should allow manual retry")
	}
}

func TestPartialSwitchesPreservesTripleAndIsolatesChannels(t *testing.T) {
	c := New()
	defer c.Close()
	c.mu.Lock()
	c.devices["1000aaa"] = map[string]any{
		"deviceid": "1000aaa",
		"name":     "三联",
		"online":   true,
		"extra":    map[string]any{"uiid": 8.0},
		"params": map[string]any{
			"switches": []any{
				map[string]any{"outlet": 0.0, "switch": "off"},
				map[string]any{"outlet": 1.0, "switch": "off"},
				map[string]any{"outlet": 2.0, "switch": "off"},
			},
		},
	}
	c.mu.Unlock()

	// 单通道增量推送只带 outlet 1：三联不能退化成单路，且只记 outlet 1 为外部变化
	raw, _ := json.Marshal(map[string]any{
		"switches": []any{map[string]any{"outlet": 1.0, "switch": "on"}},
	})
	c.handleWS(wsMsg{Action: "update", DeviceID: "1000aaa", Params: raw})

	chans := c.CachedChannels()
	if len(chans) != 3 {
		t.Fatalf("3-gang relay must keep 3 channels after partial update, got %d: %+v", len(chans), chans)
	}
	ch0, ok0 := c.Channel("1000aaa:0")
	ch1, ok1 := c.Channel("1000aaa:1")
	ch2, ok2 := c.Channel("1000aaa:2")
	if !ok0 || !ok1 || !ok2 || *ch0.On || !*ch1.On || *ch2.On {
		t.Fatalf("unexpected channel states: ch0=%+v ch1=%+v ch2=%+v", ch0, ch1, ch2)
	}
	if _, ok := c.ExternalChangeAt("1000aaa:1"); !ok {
		t.Fatal("outlet 1 should be marked as external change")
	}
	if _, ok := c.ExternalChangeAt("1000aaa:0"); ok {
		t.Fatal("outlet 0 did not change and must not be marked")
	}

	// 手动操作通道 2（例如补光灯）不应锁死通道 0 的自动化
	c.MarkManual("1000aaa:2")
	if _, ok := c.ExternalChangeAt("1000aaa:2"); !ok {
		t.Fatal("outlet 2 should be marked manual")
	}
	if _, ok := c.ExternalChangeAt("1000aaa:0"); ok {
		t.Fatal("outlet 0 must remain unaffected by outlet 2 manual override")
	}
}

func TestApplyTokenProbesSecondAppIDWithoutPasswordLogin(t *testing.T) {
	var logins int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v2/user/login" {
			atomic.AddInt32(&logins, 1)
			_, _ = w.Write([]byte(`{"error":10014,"msg":"bad"}`))
			return
		}
		if r.Header.Get("X-CK-Appid") == communityApps[1][0] {
			_, _ = w.Write([]byte(`{"error":0,"data":{"region":"cn","user":{"apikey":"web-uk"}}}`))
			return
		}
		_, _ = w.Write([]byte(`{"error":401,"msg":"appid mismatch"}`))
	}))
	defer srv.Close()

	c := newTestClient(t, srv)
	defer c.Close()
	if err := c.ApplyToken("Bearer web-token-xyz"); err != nil {
		t.Fatalf("ApplyToken failed: %v", err)
	}
	if logins != 0 {
		t.Fatalf("ApplyToken must not trigger password login recover, got %d logins", logins)
	}
	if tk := c.Tokens(); tk.AT != "web-token-xyz" || tk.APIKey != "web-uk" {
		t.Fatalf("unexpected tokens: %+v", tk)
	}
}
