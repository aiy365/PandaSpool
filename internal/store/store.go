package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
	_ "modernc.org/sqlite"
)

type Store struct {
	DB      *sql.DB
	DataDir string
}

func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Join(dataDir, "files"), 0o700); err != nil {
		return nil, err
	}
	dsn := filepath.Join(dataDir, "app.sqlite3") + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	s := &Store{DB: db, DataDir: dataDir}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	cfg := s.LoadSettings()
	if cfg.AI.Token == "" {
		cfg.AI.Token = NewID()
		_ = s.SaveSettings(cfg)
	}
	return s, nil
}

func (s *Store) Close() error { return s.DB.Close() }

func (s *Store) migrate() error {
	_, err := s.DB.Exec(`
CREATE TABLE IF NOT EXISTS meta (
  k TEXT PRIMARY KEY,
  v TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
  k TEXT PRIMARY KEY,
  v TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS air_samples (
  ts INTEGER NOT NULL,
  zone TEXT NOT NULL,
  payload TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS air_ts ON air_samples(ts);
CREATE TABLE IF NOT EXISTS machine_snapshots (
  ts INTEGER PRIMARY KEY,
  payload TEXT NOT NULL
);
`)
	return err
}

func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (s *Store) GetMeta(k string) (string, error) {
	var v string
	err := s.DB.QueryRow(`SELECT v FROM meta WHERE k=?`, k).Scan(&v)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return v, err
}

func (s *Store) SetMeta(k, v string) error {
	_, err := s.DB.Exec(`INSERT INTO meta(k,v) VALUES(?,?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, k, v)
	return err
}

func (s *Store) HasAdmin() bool {
	v, _ := s.GetMeta("admin_username")
	return v != ""
}

func (s *Store) AdminUsername() string {
	v, _ := s.GetMeta("admin_username")
	return v
}

func (s *Store) SetAdmin(user, password string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := s.SetMeta("admin_username", strings.TrimSpace(user)); err != nil {
		return err
	}
	return s.SetMeta("admin_password", string(hash))
}

func (s *Store) CheckAdmin(user, password string) bool {
	u, _ := s.GetMeta("admin_username")
	h, _ := s.GetMeta("admin_password")
	if u == "" || u != user {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(h), []byte(password)) == nil
}

type Settings struct {
	Site struct {
		Title string `json:"title"`
	} `json:"site"`
	Bambu struct {
		Region      string `json:"region"`
		Account     string `json:"account"`
		Password    string `json:"password,omitempty"`
		PrinterSN   string `json:"printer_sn"`
		AccessToken string `json:"access_token,omitempty"`
		LanHost     string `json:"lan_host"`
		LanCode     string `json:"lan_code,omitempty"`
	} `json:"bambu"`
	EWeLink EWeLinkSettings `json:"ewelink"`
	Ezviz   struct {
		Enabled       bool   `json:"enabled"`
		AppKey        string `json:"app_key"`
		AppSecret     string `json:"app_secret"`
		DeviceSerial  string `json:"device_serial"`
		Channel       string `json:"channel"`
		VerifyCode    string `json:"verify_code"`
		Rotation      string `json:"rotation"`
		Crop          string `json:"crop"`
		AccessToken   string `json:"access_token,omitempty"`
		TokenExpireAt int64  `json:"token_expire_at,omitempty"`
	} `json:"ezviz"`
	Air struct {
		Token string `json:"token"`
	} `json:"air"`
	AI struct {
		Token    string `json:"token"`
		Endpoint string `json:"endpoint"`
		APIKey   string `json:"api_key,omitempty"`
		Model    string `json:"model"`
		Provider string `json:"provider"`
	} `json:"ai"`
	Desk struct {
		Token string `json:"token"`
	} `json:"desk"`
	Weather struct {
		Name           string  `json:"name"`
		Lat            float64 `json:"lat"`
		Lon            float64 `json:"lon"`
		ColdThresholdC float64 `json:"cold_threshold_c"` // 室外低于此温度进入低温模式
	} `json:"weather"`
	Pomodoro struct {
		WorkMin      int  `json:"work_min"`       // 专注分钟
		BreakMin     int  `json:"break_min"`      // 短休息分钟
		LongBreakMin int  `json:"long_break_min"` // 每长休息分钟
		LongEvery    int  `json:"long_every"`     // 每几个番茄一次长休息
		Notify       bool `json:"notify"`         // 阶段结束推企业微信
	} `json:"pomodoro"`
	Automations struct {
		BoxAlwaysOn       bool `json:"box_always_on"`
		PrintBoostMinutes int  `json:"print_boost_minutes"`
		RoomOnPresence    bool `json:"room_on_presence"`
		// 自动化与手动操作冲突时，手动改完多少分钟内自动化不接管（0 = 自动化永远赢）
		ManualOverrideMinutes int `json:"manual_override_minutes"`
		// 低温模式：打印中关闭出风净化，打印结束后开这么多分钟排气
		ColdBoostMinutes int `json:"cold_boost_minutes"`
		// 打印完成多少分钟后推企业微信
		NotifyDelayMinutes int    `json:"notify_delay_minutes"`
		LarkWebhook        string `json:"lark_webhook"`
		PushPlusToken      string `json:"pushplus_token"`
		WxPusherAppToken   string `json:"wxpusher_app_token"`
		WxPusherUID        string `json:"wxpusher_uid"`
		WeComCorpID        string `json:"wecom_corpid"`
		WeComSecret        string `json:"wecom_secret"`
		WeComAgentID       string `json:"wecom_agentid"`
		WeComAESKey        string `json:"wecom_aeskey"`
		WeComToUser        string `json:"wecom_touser"`
	} `json:"automations"`
}

func DefaultSettings() Settings {
	var s Settings
	s.Site.Title = "PandaSpool"
	s.Bambu.Region = "cn"
	s.EWeLink.Region = "cn"
	s.Ezviz.Channel = "1"
	s.Ezviz.Enabled = true
	s.Automations.BoxAlwaysOn = true
	s.Automations.PrintBoostMinutes = 10
	s.Automations.RoomOnPresence = true
	s.Automations.ManualOverrideMinutes = 30
	s.Automations.ColdBoostMinutes = 20
	s.Automations.NotifyDelayMinutes = 15
	s.Weather.ColdThresholdC = 5
	s.Pomodoro.WorkMin = 25
	s.Pomodoro.BreakMin = 5
	s.Pomodoro.LongBreakMin = 15
	s.Pomodoro.LongEvery = 4
	s.Pomodoro.Notify = true
	return s
}

// Actuator 是一路有业务名字的执行器（替代原先写死的 4 个槽位）。
type Actuator struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Ref  string `json:"ref"`            // deviceid 或 deviceid:outlet
	Icon string `json:"icon,omitempty"` // 一个 emoji
	Role string `json:"role,omitempty"` // light / box_always / box_print / room；空 = 仅手动
}

type EWeLinkSettings struct {
	Region        string     `json:"region"`
	Account       string     `json:"account"`
	Password      string     `json:"password,omitempty"`
	AppID         string     `json:"app_id"`
	AppSecret     string     `json:"app_secret"`
	AccessToken   string     `json:"access_token,omitempty"`
	RefreshToken  string     `json:"refresh_token,omitempty"`
	UserAPIKey    string     `json:"user_apikey,omitempty"`
	TokenIssuedAt int64      `json:"token_issued_at,omitempty"`
	Actuators     []Actuator `json:"actuators,omitempty"`

	// 旧版 4 个写死的槽位。现在只是 actuators 里 role 的镜像，供老前端 / 老逻辑读取；
	// 保存时若 actuators 为空而这里非空，会自动迁移成 actuators。
	Light     string `json:"light"`
	BoxAlways string `json:"box_always"`
	BoxPrint  string `json:"box_print"`
	Room      string `json:"room"`
}

// Roles 是自动化认得的角色：键为 role，值为界面文案。
var Roles = []struct{ Key, Label string }{
	{"light", "补光灯"},
	{"box_always", "常开（一直开）"},
	{"box_print", "打印联动（打印中开 · 结束后延时关）"},
	{"room", "仓外·有人感应开"},
}

func (e *EWeLinkSettings) RoleRef(role string) string {
	for _, a := range e.Actuators {
		if a.Role == role && a.Ref != "" {
			return a.Ref
		}
	}
	return ""
}

// normalize 把 actuators 整理成"ID 唯一、每个角色最多一个"，并把旧字段镜像过去。
// 旧字段有值而 actuators 为空时自动迁移（升级兼容）。
func (e *EWeLinkSettings) normalize() {
	legacy := map[string]string{
		"light": e.Light, "box_always": e.BoxAlways, "box_print": e.BoxPrint, "room": e.Room,
	}
	if len(e.Actuators) == 0 {
		for _, r := range Roles {
			if ref := legacy[r.Key]; ref != "" {
				e.Actuators = append(e.Actuators, Actuator{ID: r.Key, Name: r.Label, Ref: ref, Icon: "🔌", Role: r.Key})
			}
		}
	}
	seenID, seenRole := map[string]bool{}, map[string]bool{}
	out := e.Actuators[:0]
	for _, a := range e.Actuators {
		// ref 允许为空：执行器可以先建好再绑（界面显示"未绑定"）
		a.Ref = strings.TrimSpace(a.Ref)
		if a.ID == "" || seenID[a.ID] {
			a.ID = NewID()
		}
		seenID[a.ID] = true
		if a.Role != "" {
			if _, known := roleLabel(a.Role); !known || seenRole[a.Role] {
				a.Role = ""
			} else {
				seenRole[a.Role] = true
			}
		}
		if strings.TrimSpace(a.Name) == "" {
			a.Name = roleDefaultName(a.Role)
		}
		if a.Icon == "" {
			a.Icon = "🔌"
		}
		out = append(out, a)
	}
	e.Actuators = out
	e.Light, e.BoxAlways, e.BoxPrint, e.Room = e.RoleRef("light"), e.RoleRef("box_always"), e.RoleRef("box_print"), e.RoleRef("room")
}

func roleLabel(role string) (string, bool) {
	for _, r := range Roles {
		if r.Key == role {
			return r.Label, true
		}
	}
	return "", false
}

func roleDefaultName(role string) string {
	if l, ok := roleLabel(role); ok {
		return l
	}
	return "执行器"
}

func (s *Store) LoadSettings() Settings {
	out := DefaultSettings()
	var raw string
	err := s.DB.QueryRow(`SELECT v FROM settings WHERE k='app'`).Scan(&raw)
	if err != nil {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	if out.Automations.PrintBoostMinutes <= 0 {
		out.Automations.PrintBoostMinutes = 10
	}
	if out.Automations.ColdBoostMinutes <= 0 {
		out.Automations.ColdBoostMinutes = 20
	}
	if out.Automations.NotifyDelayMinutes <= 0 {
		out.Automations.NotifyDelayMinutes = 15
	}
	if out.Pomodoro.WorkMin <= 0 {
		out.Pomodoro.WorkMin = 25
	}
	if out.Pomodoro.BreakMin <= 0 {
		out.Pomodoro.BreakMin = 5
	}
	if out.Pomodoro.LongBreakMin <= 0 {
		out.Pomodoro.LongBreakMin = 15
	}
	if out.Pomodoro.LongEvery <= 0 {
		out.Pomodoro.LongEvery = 4
	}
	if out.Site.Title == "" {
		out.Site.Title = "PandaSpool"
	}
	out.EWeLink.normalize()
	return out
}

func (s *Store) SaveSettings(in Settings) error {
	cur := s.LoadSettings()

	newBambuPass := in.Bambu.Password != "" && in.Bambu.Password != "********" && cur.Bambu.Password != "" && in.Bambu.Password != cur.Bambu.Password
	bambuAccChanged := in.Bambu.Account != "" && cur.Bambu.Account != "" && in.Bambu.Account != cur.Bambu.Account
	if in.Bambu.Password == "" || in.Bambu.Password == "********" {
		in.Bambu.Password = cur.Bambu.Password
	}
	if in.Bambu.AccessToken == "" || in.Bambu.AccessToken == "********" {
		if newBambuPass || bambuAccChanged {
			in.Bambu.AccessToken = ""
		} else {
			in.Bambu.AccessToken = cur.Bambu.AccessToken
		}
	}
	if in.Bambu.LanCode == "" || in.Bambu.LanCode == "********" {
		in.Bambu.LanCode = cur.Bambu.LanCode
	}

	newEWPass := in.EWeLink.Password != "" && in.EWeLink.Password != "********" && in.EWeLink.Password != cur.EWeLink.Password
	ewAccountChanged := in.EWeLink.Account != "" && in.EWeLink.Account != cur.EWeLink.Account
	if in.EWeLink.Password == "" || in.EWeLink.Password == "********" {
		in.EWeLink.Password = cur.EWeLink.Password
	}
	if in.EWeLink.AppSecret == "" || in.EWeLink.AppSecret == "********" {
		in.EWeLink.AppSecret = cur.EWeLink.AppSecret
	}
	if (in.EWeLink.AccessToken == "" || in.EWeLink.AccessToken == "********") && !newEWPass && !ewAccountChanged {
		in.EWeLink.AccessToken = cur.EWeLink.AccessToken
	}
	if (in.EWeLink.RefreshToken == "" || in.EWeLink.RefreshToken == "********") && !newEWPass && !ewAccountChanged {
		in.EWeLink.RefreshToken = cur.EWeLink.RefreshToken
	}
	if (in.EWeLink.UserAPIKey == "" || in.EWeLink.UserAPIKey == "********") && !newEWPass && !ewAccountChanged {
		in.EWeLink.UserAPIKey = cur.EWeLink.UserAPIKey
	}
	if in.EWeLink.TokenIssuedAt == 0 && !newEWPass && !ewAccountChanged {
		in.EWeLink.TokenIssuedAt = cur.EWeLink.TokenIssuedAt
	}
	if newEWPass || ewAccountChanged {
		// 换了账号/密码：旧令牌全部作废，让客户端按新凭据重新登录
		in.EWeLink.AccessToken, in.EWeLink.RefreshToken, in.EWeLink.UserAPIKey = "", "", ""
		in.EWeLink.TokenIssuedAt = 0
	}
	// 老前端/其他客户端没带 actuators 字段（nil）就沿用现有表；带了（哪怕空数组）以它为准
	if in.EWeLink.Actuators == nil {
		in.EWeLink.Actuators = cur.EWeLink.Actuators
	}
	in.EWeLink.normalize()

	newEzSecret := in.Ezviz.AppSecret != "" && in.Ezviz.AppSecret != "********" && in.Ezviz.AppSecret != cur.Ezviz.AppSecret
	ezKeyChanged := in.Ezviz.AppKey != "" && in.Ezviz.AppKey != cur.Ezviz.AppKey
	if in.Ezviz.AppSecret == "" || in.Ezviz.AppSecret == "********" {
		in.Ezviz.AppSecret = cur.Ezviz.AppSecret
	}
	if in.Ezviz.VerifyCode == "" || in.Ezviz.VerifyCode == "********" {
		in.Ezviz.VerifyCode = cur.Ezviz.VerifyCode
	}
	if (in.Ezviz.AccessToken == "" || in.Ezviz.AccessToken == "********") && !newEzSecret && !ezKeyChanged {
		in.Ezviz.AccessToken = cur.Ezviz.AccessToken
	} else if newEzSecret || ezKeyChanged {
		in.Ezviz.AccessToken = ""
		in.Ezviz.TokenExpireAt = 0
	}
	if in.Ezviz.TokenExpireAt == 0 && !newEzSecret && !ezKeyChanged {
		in.Ezviz.TokenExpireAt = cur.Ezviz.TokenExpireAt
	}

	if in.Automations.WeComSecret == "" || in.Automations.WeComSecret == "********" {
		in.Automations.WeComSecret = cur.Automations.WeComSecret
	}
	if in.Automations.WeComAESKey == "" || in.Automations.WeComAESKey == "********" {
		in.Automations.WeComAESKey = cur.Automations.WeComAESKey
	}
	if in.Automations.LarkWebhook == "" || in.Automations.LarkWebhook == "********" {
		in.Automations.LarkWebhook = cur.Automations.LarkWebhook
	}
	if in.Automations.PushPlusToken == "" || in.Automations.PushPlusToken == "********" {
		in.Automations.PushPlusToken = cur.Automations.PushPlusToken
	}
	if in.Automations.WxPusherAppToken == "" || in.Automations.WxPusherAppToken == "********" {
		in.Automations.WxPusherAppToken = cur.Automations.WxPusherAppToken
	}
	if in.Air.Token == "" || in.Air.Token == "********" {
		in.Air.Token = cur.Air.Token
	}
	if in.Air.Token == "" {
		in.Air.Token = NewID()
	}
	if in.AI.Token == "" || in.AI.Token == "********" {
		in.AI.Token = cur.AI.Token
	}
	if in.AI.Token == "" {
		in.AI.Token = NewID()
	}
	if in.Desk.Token == "" || in.Desk.Token == "********" {
		in.Desk.Token = cur.Desk.Token
	}
	if in.Desk.Token == "" {
		in.Desk.Token = NewID()
	}
	if in.AI.APIKey == "" || in.AI.APIKey == "********" {
		in.AI.APIKey = cur.AI.APIKey
	}
	if in.Automations.PrintBoostMinutes <= 0 {
		in.Automations.PrintBoostMinutes = cur.Automations.PrintBoostMinutes
	}
	if in.Automations.PrintBoostMinutes <= 0 {
		in.Automations.PrintBoostMinutes = 10
	}
	if in.Automations.NotifyDelayMinutes <= 0 {
		in.Automations.NotifyDelayMinutes = cur.Automations.NotifyDelayMinutes
	}
	if in.Automations.NotifyDelayMinutes <= 0 {
		in.Automations.NotifyDelayMinutes = 15
	}
	if in.Automations.ColdBoostMinutes <= 0 {
		in.Automations.ColdBoostMinutes = cur.Automations.ColdBoostMinutes
	}
	if in.Automations.ColdBoostMinutes <= 0 {
		in.Automations.ColdBoostMinutes = 20
	}
	if in.Weather.Name == "" && in.Weather.Lat == 0 && in.Weather.Lon == 0 && in.Weather.ColdThresholdC == 0 &&
		(cur.Weather.Name != "" || cur.Weather.Lat != 0 || cur.Weather.Lon != 0) {
		in.Weather = cur.Weather
	}
	// 番茄钟时长：没带或非法就沿用旧值，再不行给默认，别存成 0
	if in.Pomodoro.WorkMin <= 0 {
		in.Pomodoro.WorkMin = cur.Pomodoro.WorkMin
	}
	if in.Pomodoro.WorkMin <= 0 {
		in.Pomodoro.WorkMin = 25
	}
	if in.Pomodoro.BreakMin <= 0 {
		in.Pomodoro.BreakMin = cur.Pomodoro.BreakMin
	}
	if in.Pomodoro.BreakMin <= 0 {
		in.Pomodoro.BreakMin = 5
	}
	if in.Pomodoro.LongBreakMin <= 0 {
		in.Pomodoro.LongBreakMin = cur.Pomodoro.LongBreakMin
	}
	if in.Pomodoro.LongBreakMin <= 0 {
		in.Pomodoro.LongBreakMin = 15
	}
	if in.Pomodoro.LongEvery <= 0 {
		in.Pomodoro.LongEvery = cur.Pomodoro.LongEvery
	}
	if in.Pomodoro.LongEvery <= 0 {
		in.Pomodoro.LongEvery = 4
	}
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(`INSERT INTO settings(k,v) VALUES('app',?) ON CONFLICT(k) DO UPDATE SET v=excluded.v`, string(b))
	return err
}

func Redact(in Settings) Settings {
	if in.Bambu.Password != "" {
		in.Bambu.Password = "********"
	}
	if in.Bambu.AccessToken != "" {
		in.Bambu.AccessToken = "********"
	}
	if in.Bambu.LanCode != "" {
		in.Bambu.LanCode = "********"
	}
	if in.EWeLink.Password != "" {
		in.EWeLink.Password = "********"
	}
	if in.EWeLink.AppSecret != "" {
		in.EWeLink.AppSecret = "********"
	}
	if in.EWeLink.AccessToken != "" {
		in.EWeLink.AccessToken = "********"
	}
	if in.EWeLink.RefreshToken != "" {
		in.EWeLink.RefreshToken = "********"
	}
	if in.EWeLink.UserAPIKey != "" {
		in.EWeLink.UserAPIKey = "********"
	}
	if in.Ezviz.AppSecret != "" {
		in.Ezviz.AppSecret = "********"
	}
	if in.Ezviz.VerifyCode != "" {
		in.Ezviz.VerifyCode = "********"
	}
	if in.Ezviz.AccessToken != "" {
		in.Ezviz.AccessToken = "********"
	}
	if in.Automations.WeComSecret != "" {
		in.Automations.WeComSecret = "********"
	}
	if in.Automations.WeComAESKey != "" {
		in.Automations.WeComAESKey = "********"
	}
	if in.Automations.LarkWebhook != "" {
		in.Automations.LarkWebhook = "********"
	}
	if in.Automations.PushPlusToken != "" {
		in.Automations.PushPlusToken = "********"
	}
	if in.Automations.WxPusherAppToken != "" {
		in.Automations.WxPusherAppToken = "********"
	}
	if in.Air.Token != "" {
		in.Air.Token = "********"
	}
	if in.AI.Token != "" {
		in.AI.Token = "********"
	}
	if in.Desk.Token != "" {
		in.Desk.Token = "********"
	}
	if in.AI.APIKey != "" {
		in.AI.APIKey = "********"
	}
	return in
}

func (s *Store) InsertAir(ts int64, zone string, payload []byte) error {
	_, err := s.DB.Exec(`INSERT INTO air_samples(ts,zone,payload) VALUES(?,?,?)`, ts, zone, string(payload))
	return err
}

func (s *Store) RecentAirByZone(limit int, zone string) ([]map[string]any, error) {
	if limit <= 0 {
		limit = 200
	}
	var rows *sql.Rows
	var err error
	if zone == "" {
		rows, err = s.DB.Query(`SELECT ts,zone,payload FROM air_samples ORDER BY ts DESC LIMIT ?`, limit)
	} else {
		rows, err = s.DB.Query(`SELECT ts,zone,payload FROM air_samples WHERE zone=? ORDER BY ts DESC LIMIT ?`, zone, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var ts int64
		var z, payload string
		if err := rows.Scan(&ts, &z, &payload); err != nil {
			return nil, err
		}
		var body any
		_ = json.Unmarshal([]byte(payload), &body)
		out = append(out, map[string]any{"ts": ts, "zone": z, "data": body})
	}
	if out == nil {
		out = []map[string]any{}
	}
	return out, rows.Err()
}

func (s *Store) RecentAir(limit int) ([]map[string]any, error) {
	return s.RecentAirByZone(limit, "")
}

func (s *Store) LatestAirByZone(zone string) (map[string]any, error) {
	row := s.DB.QueryRow(`SELECT ts,zone,payload FROM air_samples WHERE zone=? ORDER BY ts DESC LIMIT 1`, zone)
	var ts int64
	var z, payload string
	if err := row.Scan(&ts, &z, &payload); err != nil {
		return nil, err
	}
	var body any
	_ = json.Unmarshal([]byte(payload), &body)
	return map[string]any{"ts": ts, "zone": z, "data": body}, nil
}

func (s *Store) LatestMachineAir() (map[string]any, error) {
	row := s.DB.QueryRow(`SELECT ts,zone,payload FROM air_samples WHERE zone!='mobile' ORDER BY ts DESC LIMIT 1`)
	var ts int64
	var z, payload string
	if err := row.Scan(&ts, &z, &payload); err != nil {
		return nil, err
	}
	var body any
	_ = json.Unmarshal([]byte(payload), &body)
	return map[string]any{"ts": ts, "zone": z, "data": body}, nil
}

func (s *Store) SaveSnapshot(payload []byte) error {
	_, err := s.DB.Exec(`INSERT INTO machine_snapshots(ts,payload) VALUES(?,?)
		ON CONFLICT(ts) DO UPDATE SET payload=excluded.payload`, time.Now().Unix(), string(payload))
	return err
}

func MustJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}

func (s *Store) SessionSecret() ([]byte, error) {
	v, err := s.GetMeta("session_secret")
	if err != nil {
		return nil, err
	}
	if v == "" {
		v = NewID() + NewID()
		if err := s.SetMeta("session_secret", v); err != nil {
			return nil, err
		}
	}
	return []byte(v), nil
}
