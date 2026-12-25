package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pandaspool/internal/store"
)

func newMockWeComServer(t *testing.T, titles chan<- string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cgi-bin/gettoken":
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok","access_token":"wc-tok"}`))
		case "/cgi-bin/message/send":
			var body struct {
				TextCard struct {
					Title string `json:"title"`
				} `json:"textcard"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if titles != nil {
				select {
				case titles <- body.TextCard.Title:
				default:
				}
			}
			_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
		default:
			http.NotFound(w, r)
		}
	}))
}

func newTestHTTPServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	srv, err := New(t.TempDir(), "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler)
	t.Cleanup(func() {
		ts.Close()
		_ = srv.Close()
	})
	return srv, ts
}

func TestBootstrapQuotesAndSetupLoginFlow(t *testing.T) {
	_, ts := newTestHTTPServer(t)
	hc := ts.Client()

	// Setup with quotes and backslashes in site title
	wantTitle := `Panda "Hub" \ 3D`
	setupBody, _ := json.Marshal(map[string]string{
		"title":    wantTitle,
		"username": "admin",
		"password": "test-password-123",
	})
	res, err := hc.Post(ts.URL+"/api/setup", "application/json", bytes.NewReader(setupBody))
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("setup failed: status=%v err=%v", res, err)
	}
	res.Body.Close()

	// Bootstrap must emit valid JSON preserving quotes in title
	res, err = hc.Get(ts.URL + "/api/bootstrap")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var boot struct {
		Ready      bool `json:"ready"`
		NeedsSetup bool `json:"needs_setup"`
		Site       struct {
			Title string `json:"title"`
		} `json:"site"`
	}
	if err := json.NewDecoder(res.Body).Decode(&boot); err != nil {
		t.Fatalf("/api/bootstrap returned invalid JSON: %v", err)
	}
	if !boot.Ready || boot.NeedsSetup || boot.Site.Title != wantTitle {
		t.Fatalf("unexpected bootstrap payload: %+v", boot)
	}
}

func TestDeskIncludesNestedAndFlatFields(t *testing.T) {
	srv, ts := newTestHTTPServer(t)
	cfg := srv.st.LoadSettings()
	cfg.Air.Token = "air-token-test"
	cfg.Desk.Token = "desk-token-test"
	cfg.AI.Token = "ai-token-test"
	if err := srv.st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}

	// 写入一条实时空气样本
	nowTS := time.Now().Unix()
	airPayload, _ := json.Marshal(map[string]any{
		"pm25":     14.0,
		"t_c":      24.5,
		"rh":       52.0,
		"presence": true,
	})
	if err := srv.st.InsertAir(nowTS, "room", airPayload); err != nil {
		t.Fatal(err)
	}

	// 写入打印机快照（直接通过 bambu JSON 报文入口模拟）
	rawMsg, _ := json.Marshal(map[string]any{
		"print": map[string]any{
			"gcode_state":          "RUNNING",
			"mc_percent":           float64(68),
			"mc_remaining_time":    float64(22),
			"subtask_name":         "gear_v2.gcode",
			"nozzle_temper":        float64(215),
			"nozzle_target_temper": float64(220),
			"bed_temper":           float64(60),
			"bed_target_temper":    float64(60),
			"layer_num":            float64(85),
			"total_layer_num":      float64(120),
			"lights_report": []any{
				map[string]any{"node": "chamber_light", "mode": "on"},
			},
		},
	})
	srv.bambu.InjectReportForTest(rawMsg)

	for _, tok := range []string{"desk-token-test", "ai-token-test"} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/desk", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		res, err := ts.Client().Do(req)
		if err != nil || res.StatusCode != http.StatusOK {
			t.Fatalf("GET /api/desk with token %s: res=%v err=%v", tok, res, err)
		}
		var d map[string]any
		if err := json.NewDecoder(res.Body).Decode(&d); err != nil {
			res.Body.Close()
			t.Fatal(err)
		}
		res.Body.Close()

		// Nested objects for Node B & web viewAir
		for _, k := range []string{"server_time", "bambu", "air", "pomodoro"} {
			if d[k] == nil {
				t.Fatalf("missing nested field %q in /api/desk", k)
			}
		}
		// Flat fields for Windows WPF DeskClient.cs
		if d["ok"] != true || d["printing"] != true || d["gcode_state"] != "RUNNING" {
			t.Fatalf("flat state mismatch: ok=%v printing=%v gcode=%v", d["ok"], d["printing"], d["gcode_state"])
		}
		if d["progress"] != float64(68) || d["remaining_min"] != float64(22) {
			t.Fatalf("flat progress/remaining mismatch: %v / %v", d["progress"], d["remaining_min"])
		}
		if d["job"] != "gear_v2.gcode" || d["subtask_name"] != "gear_v2.gcode" {
			t.Fatalf("flat job/subtask_name mismatch: %v / %v", d["job"], d["subtask_name"])
		}
		if d["nozzle_temp"] != float64(215) || d["bed_temp"] != float64(60) || d["chamber_light"] != true {
			t.Fatalf("flat temps/light mismatch: nozzle=%v bed=%v light=%v", d["nozzle_temp"], d["bed_temp"], d["chamber_light"])
		}
		if d["pm25"] != float64(14) || d["t_c"] != float64(24.5) || d["rh"] != float64(52) || d["presence"] != true || d["air_ts"] != float64(nowTS) {
			t.Fatalf("flat air fields mismatch: pm25=%v t_c=%v rh=%v pres=%v ts=%v", d["pm25"], d["t_c"], d["rh"], d["presence"], d["air_ts"])
		}
	}
}

func TestEzvizDisabledGatesCameraAndMonitor(t *testing.T) {
	srv, ts := newTestHTTPServer(t)
	cfg := srv.st.LoadSettings()
	cfg.Ezviz.Enabled = false
	cfg.Desk.Token = "desk-tok"
	_ = srv.st.SaveSettings(cfg)

	if err := srv.st.SetAdmin("admin", "admin123"); err != nil {
		t.Fatal(err)
	}
	// /api/camera with bearer token must return 400 when ezviz.enabled=false
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/camera", nil)
	req.Header.Set("Authorization", "Bearer desk-tok")
	res, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("GET /api/camera want 400 when ezviz.enabled=false, got %d", res.StatusCode)
	}

	// monitorTick must reset baseline and skip capture when ezviz.enabled=false
	srv.monitorSetSnapshot([]byte{0xFF, 0xD8, 0xFF})
	srv.monitorTick()
	srv.monitorMu.Lock()
	prev := srv.monitorPrev
	srv.monitorMu.Unlock()
	if prev != nil {
		t.Fatal("monitorTick should clear baseline when ezviz.enabled=false")
	}

	// POST /api/monitor/test via authenticated session must report disabled
	loginReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/login", strings.NewReader(`{"username":"admin","password":"admin123"}`))
	loginRes, err := ts.Client().Do(loginReq)
	if err != nil {
		t.Fatal(err)
	}
	cookies := loginRes.Cookies()
	loginRes.Body.Close()

	monReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/monitor/test", strings.NewReader(`{}`))
	for _, ck := range cookies {
		monReq.AddCookie(ck)
	}
	monRes, err := ts.Client().Do(monReq)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	_ = json.NewDecoder(monRes.Body).Decode(&out)
	monRes.Body.Close()
	if out["ok"] != false || out["error"] != "disabled" {
		t.Fatalf("POST /api/monitor/test expected disabled response, got %+v", out)
	}
}

func TestAutomateColdModeNormalModeManualOverrideAndNotifyDelay(t *testing.T) {
	srv, _ := newTestHTTPServer(t)
	curTime := time.Now()
	srv.pomoNow = func() time.Time { return curTime }

	// Mock eWeLink REST backend recording outlet switches
	var swMu sync.Mutex
	outletState := map[int]string{0: "off", 1: "off", 2: "off"}
	var switchCalls []string
	ewSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v2/device/thing":
			swMu.Lock()
			s0, s1, s2 := outletState[0], outletState[1], outletState[2]
			swMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"error": 0,
				"data": map[string]any{
					"thingList": []any{
						map[string]any{
							"itemType": 1,
							"itemData": map[string]any{
								"deviceid": "1000tri",
								"name":     "三联",
								"online":   true,
								"extra":    map[string]any{"uiid": 8},
								"params": map[string]any{
									"switches": []any{
										map[string]any{"outlet": 0, "switch": s0},
										map[string]any{"outlet": 1, "switch": s1},
										map[string]any{"outlet": 2, "switch": s2},
									},
								},
							},
						},
					},
				},
			})
		case "/v2/device/thing/status":
			var req struct {
				ID     string `json:"id"`
				Params struct {
					Switches []struct {
						Outlet int    `json:"outlet"`
						Switch string `json:"switch"`
					} `json:"switches"`
				} `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			swMu.Lock()
			for _, sw := range req.Params.Switches {
				outletState[sw.Outlet] = sw.Switch
				switchCalls = append(switchCalls, req.ID+":"+string(rune('0'+sw.Outlet))+"="+sw.Switch)
			}
			swMu.Unlock()
			_, _ = w.Write([]byte(`{"error":0,"data":{}}`))
		default:
			_, _ = w.Write([]byte(`{"error":0,"data":{}}`))
		}
	}))
	defer ewSrv.Close()

	// Mock WeCom notification receiver
	notifyTitles := make(chan string, 4)
	wcSrv := newMockWeComServer(t, notifyTitles)
	defer wcSrv.Close()
	oldWeCom := wecomBaseURL
	wecomBaseURL = wcSrv.URL
	defer func() { wecomBaseURL = oldWeCom }()

	cfg := srv.st.LoadSettings()
	cfg.EWeLink.Account = "13800138000"
	cfg.EWeLink.AccessToken = "test-at"
	cfg.EWeLink.Actuators = []store.Actuator{
		{ID: "a0", Name: "常开", Ref: "1000tri:0", Role: "box_always"},
		{ID: "a1", Name: "打印净化", Ref: "1000tri:1", Role: "box_print"},
		{ID: "a2", Name: "车间排风", Ref: "1000tri:2", Role: "room"},
	}
	cfg.Weather.Name = "哈尔滨"
	cfg.Weather.Lat = 45.75
	cfg.Weather.Lon = 126.63
	cfg.Weather.ColdThresholdC = 5.0
	cfg.Automations.BoxAlwaysOn = true
	cfg.Automations.ColdBoostMinutes = 20
	cfg.Automations.PrintBoostMinutes = 10
	cfg.Automations.RoomOnPresence = true
	cfg.Automations.ManualOverrideMinutes = 30
	cfg.Automations.NotifyDelayMinutes = 15
	cfg.Automations.WeComCorpID = "ww-test"
	cfg.Automations.WeComSecret = "sec-test"
	if err := srv.st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	srv.ew.SetTestServerForServerTest(ewSrv.URL, "test-at")
	if _, err := srv.ew.ReloadDevices(); err != nil {
		t.Fatal(err)
	}

	// Mock outdoor temperature: start in COLD mode (2.0°C < 5.0°C)
	var outdoorTemp atomic.Value
	outdoorTemp.Store(2.0)
	wxSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"current": map[string]any{"temperature_2m": outdoorTemp.Load().(float64)},
		})
	}))
	defer wxSrv.Close()
	srv.wx.SetTestForecastForServerTest(wxSrv.URL, cfg.Weather.Name, cfg.Weather.Lat, cfg.Weather.Lon)

	// 写入有人存在的空气样本
	airRaw, _ := json.Marshal(map[string]any{"presence": true, "pm25": 8.0})
	_ = srv.st.InsertAir(curTime.Unix(), "room", airRaw)

	// 1) 低温模式下打印中：box_print (outlet 1) 必须保持 OFF；box_always (0) 与 room (2) 应开启
	srv.bambu.InjectReportForTest([]byte(`{"print":{"gcode_state":"RUNNING","subtask_name":"part.gcode"}}`))
	srv.automateStep()
	_, _ = srv.ew.ReloadDevices()

	swMu.Lock()
	if outletState[0] != "on" || outletState[1] != "off" || outletState[2] != "on" {
		swMu.Unlock()
		t.Fatalf("cold mode during print want [on, off, on], got %v (calls=%v)", outletState, switchCalls)
	}
	swMu.Unlock()

	// 2) 打印结束：低温模式下 FinishedWithin(20m) 为真 → box_print (outlet 1) 应开启排气！
	srv.bambu.InjectReportForTest([]byte(`{"print":{"gcode_state":"FINISH","layer_num":100,"total_layer_num":100}}`))
	srv.automateStep()
	_, _ = srv.ew.ReloadDevices()

	swMu.Lock()
	if outletState[1] != "on" {
		swMu.Unlock()
		t.Fatalf("cold mode right after print finish want box_print=on, got %v", outletState)
	}
	swMu.Unlock()

	// 此时距打印结束还不到 15 分钟，不应提前推送企业微信通知
	select {
	case got := <-notifyTitles:
		t.Fatalf("premature WeCom finish notification: %s", got)
	case <-time.After(80 * time.Millisecond):
	}

	// 推进时钟 +16 分钟：超过 notify_delay_minutes(15) → 触发一次完成通知
	curTime = curTime.Add(16 * time.Minute)
	srv.automateStep()
	select {
	case got := <-notifyTitles:
		if !strings.Contains(got, "已完成 15 分钟") {
			t.Fatalf("unexpected finish notification title: %s", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected delayed finish notification after 15 minutes")
	}

	// 3) 切到常温模式（18°C >= 5°C）并重新开始打印，但先手动关掉 outlet 1：覆盖窗口内自动化不得强行改回
	outdoorTemp.Store(18.0)
	_, _, _ = srv.wx.Refresh()
	swMu.Lock()
	outletState[1] = "off"
	swMu.Unlock()
	_, _ = srv.ew.ReloadDevices()
	srv.ew.MarkManual("1000tri:1")
	srv.bambu.InjectReportForTest([]byte(`{"print":{"gcode_state":"RUNNING"}}`))
	srv.automateStep()

	swMu.Lock()
	if outletState[1] != "off" {
		swMu.Unlock()
		t.Fatalf("manual override window must prevent automation from turning outlet 1 back on, got %v", outletState)
	}
	swMu.Unlock()
}
