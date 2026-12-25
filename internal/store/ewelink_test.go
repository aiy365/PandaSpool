package store

import (
	"encoding/json"
	"testing"
)

func TestEWeLinkNormalizeMigratesLegacySlots(t *testing.T) {
	// 旧版只有 4 个写死的槽位字段 → 自动迁移成 actuators，role 保留
	var s Settings
	_ = json.Unmarshal([]byte(`{"ewelink":{"region":"cn","light":"1000b:0","box_print":"1000a","box_always":"","room":""}}`), &s)
	s.EWeLink.normalize()
	if len(s.EWeLink.Actuators) != 2 {
		t.Fatalf("want 2 actuators, got %+v", s.EWeLink.Actuators)
	}
	if s.EWeLink.RoleRef("light") != "1000b:0" || s.EWeLink.RoleRef("box_print") != "1000a" {
		t.Fatalf("role refs: %+v", s.EWeLink.Actuators)
	}
	// 旧字段是 actuators 的镜像
	if s.EWeLink.Light != "1000b:0" || s.EWeLink.BoxPrint != "1000a" {
		t.Fatalf("legacy mirror: %+v", s.EWeLink)
	}
	// 第二次 normalize 幂等
	s.EWeLink.normalize()
	if len(s.EWeLink.Actuators) != 2 {
		t.Fatalf("normalize should be idempotent: %+v", s.EWeLink.Actuators)
	}
}

func TestEWeLinkNormalizeDedupes(t *testing.T) {
	var s Settings
	_ = json.Unmarshal([]byte(`{"ewelink":{"actuators":[
		{"id":"a","name":"","ref":"1000a:1","icon":"","role":"box_print"},
		{"id":"a","name":"重复ID","ref":"1000a:2","role":"box_print"},
		{"id":"c","name":"空绑定","ref":"  "},
		{"id":"d","name":"手动","ref":"1000a:0","role":"whatever"}
	]}}`), &s)
	s.EWeLink.normalize()
	a := s.EWeLink.Actuators
	if len(a) != 4 {
		t.Fatalf("want 4 (空绑定保留，等界面去绑), got %+v", a)
	}
	if a[0].ID != "a" || a[0].Name != Roles[2].Label || a[0].Icon != "🔌" {
		t.Fatalf("默认名字/图标: %+v", a[0])
	}
	if a[1].ID == "a" || a[1].Role != "" {
		t.Fatalf("重复 ID 要重生成、重复角色要清空: %+v", a[1])
	}
	if a[2].Ref != "" {
		t.Fatalf("空绑定应保持为空: %+v", a[2])
	}
	if a[3].Role != "" {
		t.Fatalf("未知角色要清空: %+v", a[3])
	}
	if s.EWeLink.RoleRef("box_print") != "1000a:1" {
		t.Fatalf("第一个 box_print 应保留: %+v", a)
	}
}

func TestSaveSettingsEWeLinkTokenRules(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	// 先保存账号密码（首次设置密码在 SaveSettings 里算"新密码"，会清 token，所以分两步）
	base := DefaultSettings()
	base.EWeLink.Account = "13800138000"
	base.EWeLink.Password = "pw"
	if err := st.SaveSettings(base); err != nil {
		t.Fatal(err)
	}
	base = st.LoadSettings()
	base.EWeLink.AccessToken = "at-1"
	base.EWeLink.RefreshToken = "rt-1"
	base.EWeLink.UserAPIKey = "uk-1"
	base.EWeLink.TokenIssuedAt = 1700000000
	base.EWeLink.Actuators = []Actuator{{ID: "light", Name: "补光", Ref: "1000b:0", Icon: "💡", Role: "light"}}
	if err := st.SaveSettings(base); err != nil {
		t.Fatal(err)
	}

	// 前端 PUT 不带 token 字段（也不带 actuators）：全部沿用
	var put Settings
	_ = json.Unmarshal([]byte(`{"ewelink":{"region":"cn","account":"13800138000","password":"","app_id":"","app_secret":"","light":"","box_always":"","box_print":"","room":""}}`), &put)
	if err := st.SaveSettings(put); err != nil {
		t.Fatal(err)
	}
	got := st.LoadSettings()
	if got.EWeLink.AccessToken != "at-1" || got.EWeLink.RefreshToken != "rt-1" || got.EWeLink.UserAPIKey != "uk-1" || got.EWeLink.TokenIssuedAt != 1700000000 {
		t.Fatalf("token 字段应沿用: %+v", got.EWeLink)
	}
	if got.EWeLink.RoleRef("light") != "1000b:0" {
		t.Fatalf("没带 actuators 时应沿用现有表: %+v", got.EWeLink.Actuators)
	}

	// 带了空 actuators → 清空
	put.EWeLink.Actuators = []Actuator{}
	_ = st.SaveSettings(put)
	if n := len(st.LoadSettings().EWeLink.Actuators); n != 0 {
		t.Fatalf("空数组应清空执行器表, got %d", n)
	}

	// 改密码 → 旧 token 全部作废
	put.EWeLink.Password = "pw2"
	_ = st.SaveSettings(put)
	got = st.LoadSettings()
	if got.EWeLink.AccessToken != "" || got.EWeLink.RefreshToken != "" || got.EWeLink.UserAPIKey != "" || got.EWeLink.TokenIssuedAt != 0 {
		t.Fatalf("改密码后旧凭据应作废: %+v", got.EWeLink)
	}
	if got.EWeLink.Password != "pw2" {
		t.Fatalf("新密码应保存: %q", got.EWeLink.Password)
	}

	// 脱敏：user_apikey 不外泄
	got.EWeLink.UserAPIKey = "secret"
	red := Redact(got)
	if red.EWeLink.UserAPIKey != "********" || red.EWeLink.TokenIssuedAt != 0 {
		t.Fatalf("Redact: %+v", red.EWeLink)
	}
}

func TestOpenPragmas(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	var jm string
	var syncMode, fk, bt int
	if err := st.DB.QueryRow(`PRAGMA journal_mode`).Scan(&jm); err != nil || jm != "wal" {
		t.Fatalf("journal_mode=%q err=%v", jm, err)
	}
	if err := st.DB.QueryRow(`PRAGMA synchronous`).Scan(&syncMode); err != nil || syncMode != 1 {
		t.Fatalf("synchronous=%d (want 1=NORMAL) err=%v", syncMode, err)
	}
	if err := st.DB.QueryRow(`PRAGMA foreign_keys`).Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("foreign_keys=%d err=%v", fk, err)
	}
	if err := st.DB.QueryRow(`PRAGMA busy_timeout`).Scan(&bt); err != nil || bt != 5000 {
		t.Fatalf("busy_timeout=%d err=%v", bt, err)
	}
}

func TestRedactAndRoundTripAllSecretsAndCredentialInvalidation(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	cfg := DefaultSettings()
	cfg.Site.Title = `Panda "Hub"`
	cfg.Bambu.Account = "bambu@example.com"
	cfg.Bambu.Password = "bambu-pw"
	cfg.Bambu.LanHost = "192.168.1.88"
	cfg.Bambu.LanCode = "12345678"
	cfg.EWeLink.Account = "13800138000"
	cfg.EWeLink.Password = "ew-pw"
	cfg.EWeLink.AppID = "app-1"
	cfg.EWeLink.AppSecret = "ew-app-sec"
	cfg.Ezviz.AppKey = "ez-key"
	cfg.Ezviz.AppSecret = "ez-sec"
	cfg.Ezviz.VerifyCode = "ABCDEF"
	cfg.Air.Token = "air-tok-1"
	cfg.AI.Token = "ai-tok-1"
	cfg.AI.APIKey = "sk-vision-1"
	cfg.Desk.Token = "desk-tok-1"
	cfg.Weather.Name = "北京"
	cfg.Weather.Lat = 39.9
	cfg.Weather.Lon = 116.4
	cfg.Weather.ColdThresholdC = 0 // 显式 0°C 冰点阈值必须保留
	cfg.Automations.WeComSecret = "wc-sec"
	cfg.Automations.WeComAESKey = "wc-aes"
	cfg.Automations.LarkWebhook = "https://open.feishu.cn/hook/sec"
	cfg.Automations.PushPlusToken = "pp-tok"
	cfg.Automations.WxPusherAppToken = "wx-tok"
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}
	// 第二步写入登录后的持久化令牌
	cfg = st.LoadSettings()
	cfg.Bambu.AccessToken = "bambu-at-1"
	cfg.EWeLink.AccessToken = "ew-at-1"
	cfg.EWeLink.RefreshToken = "ew-rt-1"
	cfg.EWeLink.UserAPIKey = "ew-uk-1"
	cfg.EWeLink.TokenIssuedAt = 1700000000
	cfg.Ezviz.AccessToken = "ez-at-1"
	cfg.Ezviz.TokenExpireAt = 1800000000000
	if err := st.SaveSettings(cfg); err != nil {
		t.Fatal(err)
	}

	red := Redact(st.LoadSettings())
	for name, val := range map[string]string{
		"Bambu.Password":       red.Bambu.Password,
		"Bambu.AccessToken":    red.Bambu.AccessToken,
		"Bambu.LanCode":        red.Bambu.LanCode,
		"EWeLink.Password":     red.EWeLink.Password,
		"EWeLink.AppSecret":    red.EWeLink.AppSecret,
		"EWeLink.AccessToken":  red.EWeLink.AccessToken,
		"EWeLink.RefreshToken": red.EWeLink.RefreshToken,
		"EWeLink.UserAPIKey":   red.EWeLink.UserAPIKey,
		"Ezviz.AppSecret":      red.Ezviz.AppSecret,
		"Ezviz.VerifyCode":     red.Ezviz.VerifyCode,
		"Ezviz.AccessToken":    red.Ezviz.AccessToken,
		"Air.Token":            red.Air.Token,
		"AI.Token":             red.AI.Token,
		"AI.APIKey":            red.AI.APIKey,
		"Desk.Token":           red.Desk.Token,
		"WeComSecret":          red.Automations.WeComSecret,
		"WeComAESKey":          red.Automations.WeComAESKey,
		"LarkWebhook":          red.Automations.LarkWebhook,
		"PushPlusToken":        red.Automations.PushPlusToken,
		"WxPusherAppToken":     red.Automations.WxPusherAppToken,
	} {
		if val != "********" {
			t.Fatalf("%s not redacted: got %q", name, val)
		}
	}

	// 把脱敏后的 "********" 原样 PUT 回 SaveSettings：所有真实密钥与 token 均不得丢失或被误判为改密码
	if err := st.SaveSettings(red); err != nil {
		t.Fatal(err)
	}
	after := st.LoadSettings()
	if after.Bambu.Password != "bambu-pw" || after.Bambu.AccessToken != "bambu-at-1" || after.Bambu.LanCode != "12345678" {
		t.Fatalf("bambu secrets lost on ******** round-trip: %+v", after.Bambu)
	}
	if after.EWeLink.Password != "ew-pw" || after.EWeLink.AccessToken != "ew-at-1" || after.EWeLink.RefreshToken != "ew-rt-1" || after.EWeLink.UserAPIKey != "ew-uk-1" {
		t.Fatalf("ewelink secrets wiped on ******** round-trip: %+v", after.EWeLink)
	}
	if after.Ezviz.AppSecret != "ez-sec" || after.Ezviz.VerifyCode != "ABCDEF" || after.Ezviz.AccessToken != "ez-at-1" {
		t.Fatalf("ezviz secrets lost on ******** round-trip: %+v", after.Ezviz)
	}
	if after.Air.Token != "air-tok-1" || after.AI.Token != "ai-tok-1" || after.AI.APIKey != "sk-vision-1" || after.Desk.Token != "desk-tok-1" {
		t.Fatalf("tokens lost on ******** round-trip: air=%s ai=%s key=%s desk=%s", after.Air.Token, after.AI.Token, after.AI.APIKey, after.Desk.Token)
	}
	if after.Automations.WeComSecret != "wc-sec" || after.Automations.WeComAESKey != "wc-aes" || after.Automations.LarkWebhook != "https://open.feishu.cn/hook/sec" {
		t.Fatalf("automation secrets lost: %+v", after.Automations)
	}
	if after.Weather.ColdThresholdC != 0 {
		t.Fatalf("explicit 0°C cold threshold must be preserved, got %v", after.Weather.ColdThresholdC)
	}

	// 修改拓竹账号与萤石 AppKey：旧 AccessToken 应立即失效
	chg := Redact(after)
	chg.Bambu.Account = "other@example.com"
	chg.Ezviz.AppKey = "ez-key-2"
	if err := st.SaveSettings(chg); err != nil {
		t.Fatal(err)
	}
	afterChg := st.LoadSettings()
	if afterChg.Bambu.AccessToken != "" {
		t.Fatalf("changing Bambu account must invalidate stale AccessToken, got %q", afterChg.Bambu.AccessToken)
	}
	if afterChg.Ezviz.AccessToken != "" || afterChg.Ezviz.TokenExpireAt != 0 {
		t.Fatalf("changing Ezviz AppKey must invalidate stale AccessToken, got %+v", afterChg.Ezviz)
	}
}
