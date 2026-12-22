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
