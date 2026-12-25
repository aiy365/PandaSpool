package ewelink

import (
	"bytes"
	"crypto/hmac"
	"crypto/md5"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Public CoolKit app credentials used by unofficial clients.
// Developer-center APPID is OAuth-only and returns 407 on /v2/user/login.
// Prefer the SonoffLAN/HA pair — it still allows password login.
// 2026-12-22 实测：R8Oq / Uw83 放行密码登录；4s1F 的 secret 已失效（sign verification failed），
// KOBx 返回 407，这两对已移除，免得它们的报错盖住真正的原因。
var communityApps = [][2]string{
	{"R8Oq3y0eSZSYdKccHlrQzT1ACCOUT9Gv", "1ve5Qk9GXfUhKAn1svnKwpAlxXkMarru"},
	{"Uw83EKZFxdif7XFXEsrpduz5YyjP7nTl", "mXLOjea0woSMvK9gw7Fjsy7YlFO4iSu6"},
}

const (
	DefaultAppID     = "R8Oq3y0eSZSYdKccHlrQzT1ACCOUT9Gv"
	DefaultAppSecret = "1ve5Qk9GXfUhKAn1svnKwpAlxXkMarru"

	// 酷宅 access token 固定 30 天过期，过期返回 402；refresh token 60 天且每次续期都发新的。
	// 提前到 20 天续一次：只要服务一直在跑，一次登录可以永久有效，不重登就不会互踢。
	refreshAfter = 20 * 24 * time.Hour
)

// Tokens 是一次登录/续期后的凭据快照，server 层用它落库（重启不丢）。
type Tokens struct {
	AT       string    `json:"at"`
	RT       string    `json:"rt"`
	APIKey   string    `json:"apikey"`
	IssuedAt time.Time `json:"issued_at"`
}

type Config struct {
	Region, Account, Password, AppID, AppSecret string
	AccessToken, RefreshToken, UserAPIKey       string
	TokenIssuedAt                               int64 // unix 秒；0 = 未知
}

// APIError 是酷宅接口返回的非零 error 码。Auth() 为真表示令牌失效，要走恢复链。
type APIError struct {
	Code int
	Msg  string
	Raw  string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("易微联接口错误(%d): %s", e.Code, describeCode(e.Code, e.Msg))
}

// Auth: 401 令牌被别处登录顶掉 / 402 令牌过期 / 406 无权限。
func (e *APIError) Auth() bool { return e.Code == 401 || e.Code == 402 || e.Code == 406 }

func describeCode(code int, msg string) string {
	switch code {
	case 401:
		return "令牌已失效（同账号在本应用别处登录会顶掉旧令牌）"
	case 402:
		return "令牌已过期"
	case 406:
		return "无权限访问该资源"
	case 407:
		return "当前 APPID 不允许此操作（如账号密码登录）"
	case 412:
		return "APPID 调用超限"
	case 429:
		return "酷宅限流（请求过于频繁，HTTP 429），稍后会自动重试"
	case 503:
		return "设备离线"
	case 504:
		return "设备无响应（离线或指令错误）"
	case 4002:
		return "设备控制失败（检查参数或设备在线状态）"
	}
	if strings.TrimSpace(msg) != "" {
		return msg
	}
	return "未知错误"
}

var (
	errNotLoggedIn = errors.New("易微联尚未登录")
	errWSDown      = errors.New("易微联实时连接未建立")
)

type Client struct {
	mu        sync.Mutex
	token, rt string
	apiKey    string // 用户 apikey，WebSocket 握手需要
	issuedAt  time.Time
	host      string
	region    string // cn / as / us / eu
	cfg       Config
	err       string
	lastOK    time.Time
	onRefresh func(Tokens)

	// 设备缓存：deviceid → itemData（/v2/device/thing 快照 + WebSocket 推送合并）
	devices   map[string]map[string]any
	devicesAt time.Time
	// 最近一次"非本系统触发"的开关变化（用户在 App 里点、按物理键）
	extChange map[string]time.Time
	// 本系统刚下发过指令的设备时间，用来把回执推送和外部变化区分开
	selfPend map[string]time.Time

	// 多个请求同时撞到 401/402 时只做一次恢复
	recoverMu sync.Mutex
	// 上次恢复失败的时间与错误：5 分钟内不再重复尝试（密码错时反复登录会被酷宅封 IP）
	recoverFailAt time.Time
	recoverErr    error
	// 凭据本身不对（密码错 / 账号被锁）：完全停止自动重试，直到用户改了账号或密码
	recoverBlocked bool
	ws             *wsState
}

// coolkit API 偶发不回包，没有超时会挂死调用方（machine/automate 轮询）。
var httpClient = &http.Client{Timeout: 15 * time.Second}

func New() *Client {
	return &Client{
		devices:   map[string]map[string]any{},
		extChange: map[string]time.Time{},
		selfPend:  map[string]time.Time{},
		ws:        newWSState(),
	}
}

func (c *Client) OnTokenRefresh(f func(Tokens)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onRefresh = f
}

func (c *Client) Tokens() Tokens {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Tokens{AT: c.token, RT: c.rt, APIKey: c.apiKey, IssuedAt: c.issuedAt}
}

// Connected 实时连接是否在线（server 据此决定走 WS query 还是 REST 快照兜底）。
func (c *Client) Connected() bool { return c.ws.connected() }

// Close 优雅关闭后台实时连接循环。
func (c *Client) Close() { c.ws.close() }

// ResetThrottle 手动触发连接测试时清除失败退避与锁定标记。
func (c *Client) ResetThrottle() {
	c.mu.Lock()
	c.recoverBlocked = false
	c.recoverErr = nil
	c.recoverFailAt = time.Time{}
	c.mu.Unlock()
}

// SetTestServerForServerTest 供 server 层单测指向本地 httptest.Server（绝不连真实酷宅云端）。
func (c *Client) SetTestServerForServerTest(host, token string) {
	c.mu.Lock()
	c.host = host
	c.region = "cn"
	c.token = token
	c.issuedAt = time.Now()
	if c.cfg.AppID == "" {
		c.cfg.AppID = DefaultAppID
	}
	if c.cfg.AppSecret == "" {
		c.cfg.AppSecret = DefaultAppSecret
	}
	c.mu.Unlock()
}

// Configure 在每次保存设置后调用。账号/密码真的变了才作废内存里的 token，
// 否则保留内存里更新的那份（避免每次保存设置都把刚续期的 token 回滚成库里的旧值）。
func (c *Client) Configure(cfg Config) {
	c.mu.Lock()
	old := c.cfg
	c.cfg = cfg
	if c.cfg.AppID == "" {
		c.cfg.AppID = DefaultAppID
	}
	if c.cfg.AppSecret == "" {
		c.cfg.AppSecret = DefaultAppSecret
	}
	c.host = hostFor(c.cfg.Region)
	c.region = regionCode(c.cfg.Region)
	accChanged := old.Account != "" && cfg.Account != old.Account
	pwChanged := old.Account != "" && cfg.Password != "" && cfg.Password != old.Password
	if accChanged || pwChanged {
		// 换了账号/密码：旧凭据全部作废，这次也不再采用配置里的旧 token
		c.token, c.rt, c.apiKey, c.issuedAt = "", "", "", time.Time{}
		c.devices = map[string]map[string]any{}
		c.devicesAt = time.Time{}
		c.err = ""
		c.recoverErr, c.recoverFailAt = nil, time.Time{}
		c.recoverBlocked = false
		c.mu.Unlock()
		c.ws.dropCurrent()
		c.ws.start(c.wsRun)
		return
	}
	if c.token == "" {
		if cfg.AccessToken != "" {
			c.token = cfg.AccessToken
		}
		if cfg.RefreshToken != "" {
			c.rt = cfg.RefreshToken
		}
		if cfg.UserAPIKey != "" {
			c.apiKey = cfg.UserAPIKey
		}
		if cfg.TokenIssuedAt > 0 {
			c.issuedAt = time.Unix(cfg.TokenIssuedAt, 0)
		}
	} else {
		// 补齐可能缺失的字段（例如从旧版本升级首次载入）
		if c.rt == "" && cfg.RefreshToken != "" {
			c.rt = cfg.RefreshToken
		}
		if c.apiKey == "" && cfg.UserAPIKey != "" {
			c.apiKey = cfg.UserAPIKey
		}
		if c.issuedAt.IsZero() && cfg.TokenIssuedAt > 0 {
			c.issuedAt = time.Unix(cfg.TokenIssuedAt, 0)
		}
	}
	c.mu.Unlock()
	c.ws.start(c.wsRun)
}

func hostFor(region string) string {
	switch regionCode(region) {
	case "as":
		return "https://as-apia.coolkit.cc"
	case "us":
		return "https://us-apia.coolkit.cc"
	case "eu":
		return "https://eu-apia.coolkit.cc"
	default:
		// Unknown text used to fall through to EU and 407 on CN accounts.
		return "https://cn-apia.coolkit.cn"
	}
}

// dispatchFor 是 WebSocket 分发接口（实时连接入口）。
func dispatchFor(region string) string {
	switch regionCode(region) {
	case "as":
		return "https://as-dispa.coolkit.cc/dispatch/app"
	case "us":
		return "https://us-dispa.coolkit.cc/dispatch/app"
	case "eu":
		return "https://eu-dispa.coolkit.cc/dispatch/app"
	default:
		return "https://cn-dispa.coolkit.cn/dispatch/app"
	}
}

func regionCode(region string) string {
	r := strings.ToLower(strings.TrimSpace(region))
	switch r {
	case "", "cn", "china", "中国", "国内", "prc":
		return "cn"
	case "as", "hk", "sg", "ap", "asia":
		return "as"
	case "us", "usa", "america":
		return "us"
	case "eu", "europe":
		return "eu"
	default:
		return "cn"
	}
}

func (c *Client) Status() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	age := -1.0
	if !c.issuedAt.IsZero() {
		age = time.Since(c.issuedAt).Hours() / 24
	}
	var lastOK int64
	if !c.lastOK.IsZero() {
		lastOK = c.lastOK.Unix()
	}
	var devicesAt int64
	if !c.devicesAt.IsZero() {
		devicesAt = c.devicesAt.Unix()
	}
	return map[string]any{
		"configured":     c.cfg.Account != "" && (c.cfg.Password != "" || c.token != ""),
		"logged_in":      c.token != "",
		"has_password":   c.cfg.Password != "",
		"has_token":      c.token != "",
		"has_refresh":    c.rt != "",
		"error":          c.err,
		"last_ok_at":     lastOK,
		"token_age_days": age,
		"region":         c.region,
		"devices_cached": len(c.devices),
		"devices_at":     devicesAt,
		"ws_connected":   c.ws.connected(),
		"ws_down_sec":    c.ws.downSeconds(),
	}
}

// ---- 登录 / 续期 / 恢复链 ----

// Login 用账号密码登录。没有密码时退而求其次用 refresh token 续期，
// 再没有就明确报错——旧版本会把库里的旧 token 当"登录成功"，结果 402 无限循环。
func (c *Client) Login() error {
	c.mu.Lock()
	cfg := c.cfg
	c.mu.Unlock()
	if cfg.Account == "" || cfg.Password == "" {
		c.mu.Lock()
		hasRT := c.rt != ""
		c.mu.Unlock()
		if hasRT {
			return c.refreshToken()
		}
		if cfg.AccessToken != "" {
			return errors.New("易微联令牌已失效，且没有密码或刷新令牌可用：请重新输入密码登录，或粘贴新的 Access Token")
		}
		return fmt.Errorf("未填写易微联账号或密码")
	}

	apps := communityApps
	if cfg.AppID != "" && cfg.AppSecret != "" && !isCommunity(cfg.AppID) {
		// Try the user-supplied pair first, then fall back. Official
		// developer APPID returns 407 on password login.
		apps = append([][2]string{{cfg.AppID, cfg.AppSecret}}, communityApps...)
	}

	var last error
	var primary error // 第一对（主）APPID 的错误：优先按它报，后面回退对的报错别覆盖它
	saw407 := false
	passwords := []string{cfg.Password, md5Hex(cfg.Password)}
appsLoop:
	for i, app := range apps {
		for _, pw := range passwords {
			if err := c.loginOnce(cfg.Account, pw, cfg.Region, app[0], app[1]); err != nil {
				code := codeOf(err)
				log.Printf("ewelink login attempt appid=%s… code=%d: %v", app[0][:6], code, err)
				if isCredentialError(code) {
					// 密码不对 / 账号被锁 / 账号不存在：换 APPID、换 md5 都不会对，
					// 再试只会把账号锁得更久，直接停
					last = err
					if i == 0 {
						primary = err
					}
					break appsLoop
				}
				if code == 429 {
					last = err // 已被限流：别再换 APPID 继续撞
					break appsLoop
				}
				if code == 407 {
					saw407 = true
					break // this APPID cannot do password login
				}
				last = err
				if i == 0 && primary == nil {
					primary = err
				}
				continue
			}
			return nil
		}
	}
	if primary != nil {
		last = primary
	}
	if last == nil {
		if saw407 {
			last = fmt.Errorf("易微联登录失败(407): 所有内置 APPID 都不允许账号密码登录。请把设置里的 APPID/SECRET 留空后重试；或从 web.ewelink.cc 登录后把 Access Token 粘贴进来")
		} else {
			last = fmt.Errorf("易微联登录失败")
		}
	}
	if codeOf(last) == 407 {
		last = fmt.Errorf("易微联登录失败(407): 当前 APPID 不允许账号密码登录。请把设置里的 APPID/SECRET 留空后重试；或从 web.ewelink.cc 登录后把 Access Token 粘贴进来")
	}
	log.Printf("ewelink login: account=%s result=%v", maskAccount(cfg.Account), last)
	if isCredentialError(codeOf(last)) {
		c.mu.Lock()
		c.recoverBlocked = true
		c.mu.Unlock()
	}
	c.mu.Lock()
	c.err = last.Error()
	c.mu.Unlock()
	return last
}

// isCredentialError: 10003 账号不存在 / 10005 密码错 / 10014 账号或密码错 / 10024 密码错太多次被临时锁定。
func isCredentialError(code int) bool {
	switch code {
	case 10003, 10005, 10014, 10024:
		return true
	}
	return false
}

func maskAccount(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= 6 {
		return "***"
	}
	return s[:3] + "***" + s[len(s)-3:]
}

func (c *Client) ApplyToken(at string) error {
	at = strings.TrimSpace(at)
	at = strings.TrimPrefix(at, "Bearer ")
	at = strings.Trim(at, "\"'")
	if at == "" {
		return fmt.Errorf("token 是空的")
	}
	// Token from the official web app may be bound to another X-CK-Appid:
	// try the configured one, then the community pairs.
	apps := communityApps
	c.mu.Lock()
	if c.cfg.AppID != "" && c.cfg.AppSecret != "" {
		apps = append([][2]string{{c.cfg.AppID, c.cfg.AppSecret}}, communityApps...)
	}
	c.mu.Unlock()
	var last error
	for _, app := range apps {
		c.mu.Lock()
		c.cfg.AppID, c.cfg.AppSecret = app[0], app[1]
		c.token, c.rt, c.issuedAt = at, "", time.Now()
		c.mu.Unlock()
		var prof struct {
			User struct {
				APIKey string `json:"apikey"`
			} `json:"user"`
			Region string `json:"region"`
		}
		if _, err := c.once(http.MethodGet, "/v2/user/profile", nil, &prof); err != nil {
			last = err
			continue
		}
		c.mu.Lock()
		if c.region == "" || c.region == "cn" {
			if rc := regionCode(prof.Region); prof.Region != "" {
				c.region = rc
				c.host = hostFor(rc)
			}
		}
		c.mu.Unlock()
		c.applyTokens(Tokens{AT: at, APIKey: prof.User.APIKey, IssuedAt: time.Now()})
		c.ws.dropCurrent()
		c.ws.start(c.wsRun)
		return nil
	}
	c.mu.Lock()
	c.token = ""
	c.err = last.Error()
	c.mu.Unlock()
	return last
}

func (c *Client) loginOnce(account, password, region, appID, appSecret string) error {
	payload := map[string]any{
		"password":    password,
		"countryCode": "+86",
	}
	if strings.Contains(account, "@") {
		payload["email"] = strings.TrimSpace(account)
	} else {
		payload["phoneNumber"] = normalizePhone(account)
	}
	host := c.hostString()
	body, status, err := c.postLogin(host, appID, appSecret, payload)
	if err != nil {
		return err
	}
	if status == http.StatusTooManyRequests {
		return &APIError{Code: 429}
	}
	parsed, raw := parseLogin(body)
	// 10004 = account lives in another region. Retry once on that host.
	if parsed.Error == 10004 && parsed.Data.Region != "" {
		host = hostFor(parsed.Data.Region)
		body, status, err = c.postLogin(host, appID, appSecret, payload)
		if err != nil {
			return err
		}
		if status == http.StatusTooManyRequests {
			return &APIError{Code: 429}
		}
		parsed, raw = parseLogin(body)
	}
	if parsed.Error != 0 || parsed.Data.At == "" {
		return &APIError{Code: parsed.Error, Msg: loginErr(parsed.Error, parsed.Msg, raw)}
	}
	rc := regionCode(parsed.Data.Region)
	apiKey := parsed.Data.APIKey
	if parsed.Data.User.APIKey != "" {
		apiKey = parsed.Data.User.APIKey
	}
	c.mu.Lock()
	c.cfg.AppID = appID
	c.cfg.AppSecret = appSecret
	if parsed.Data.Region != "" {
		c.cfg.Region = rc
	}
	c.host = host
	c.region = rc
	c.mu.Unlock()
	c.applyTokens(Tokens{AT: parsed.Data.At, RT: parsed.Data.Rt, APIKey: apiKey, IssuedAt: time.Now()})
	return nil
}

func (c *Client) postLogin(host, appID, appSecret string, payload map[string]any) ([]byte, int, error) {
	raw, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, host+"/v2/user/login", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CK-Appid", appID)
	req.Header.Set("X-CK-Nonce", nonce(8))
	req.Header.Set("Authorization", "Sign "+sign(raw, appSecret))
	res, err := httpClient.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	return body, res.StatusCode, nil
}

// refreshToken 用 refresh token 换新 access token（POST /v2/user/refresh）。
// 不重登、不踢号；响应里带新的 rt（60 天），链式滚动下去永不过期。
func (c *Client) refreshToken() error {
	c.mu.Lock()
	host, rt, appid := c.host, c.rt, c.cfg.AppID
	c.mu.Unlock()
	if rt == "" {
		return errors.New("没有刷新令牌")
	}
	raw, _ := json.Marshal(map[string]any{"rt": rt})
	req, _ := http.NewRequest(http.MethodPost, host+"/v2/user/refresh", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CK-Appid", appid)
	req.Header.Set("Authorization", "Bearer "+rt)
	res, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode == http.StatusTooManyRequests {
		return &APIError{Code: 429}
	}
	var parsed struct {
		Error int    `json:"error"`
		Msg   string `json:"msg"`
		Data  struct {
			At string `json:"at"`
			Rt string `json:"rt"`
		} `json:"data"`
	}
	_ = json.Unmarshal(body, &parsed)
	if parsed.Error != 0 || parsed.Data.At == "" {
		code := parsed.Error
		if code == 0 {
			code = 401
		}
		return fmt.Errorf("续期失败(%d): 刷新令牌已失效或已被用过（%s），改走密码登录", code, firstNonEmpty(parsed.Msg, truncate(string(body), 120)))
	}
	c.mu.Lock()
	apiKey := c.apiKey
	if parsed.Data.Rt != "" {
		c.rt = parsed.Data.Rt
	}
	c.mu.Unlock()
	c.applyTokens(Tokens{AT: parsed.Data.At, RT: c.rtString(), APIKey: apiKey, IssuedAt: time.Now()})
	return nil
}

func (c *Client) rtString() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.rt
}

func (c *Client) applyTokens(t Tokens) {
	c.mu.Lock()
	c.token, c.rt, c.apiKey, c.issuedAt = t.AT, t.RT, t.APIKey, t.IssuedAt
	c.err = ""
	c.recoverBlocked = false
	c.recoverErr = nil
	c.recoverFailAt = time.Time{}
	c.lastOK = time.Now()
	f := c.onRefresh
	c.mu.Unlock()
	if f != nil && t.AT != "" {
		f(t)
	}
}

// recover 在 401/402/406 之后调用：先 refresh（不重登、不踢号），失败再密码登录。
// dead 是撞到鉴权错误时用的那个 token；等锁期间若已被别的 goroutine 续期就直接返回。
func (c *Client) recover(dead string) error {
	c.recoverMu.Lock()
	defer c.recoverMu.Unlock()
	c.mu.Lock()
	cur, hasRT, hasPW := c.token, c.rt != "", c.cfg.Account != "" && c.cfg.Password != ""
	blocked := c.recoverBlocked
	prevErr := c.recoverErr
	failAt := c.recoverFailAt
	c.mu.Unlock()
	if cur != "" && cur != dead {
		return nil
	}
	if blocked {
		if prevErr != nil {
			return prevErr
		}
		return errors.New("易微联凭据不可用，请到设置页检查账号或密码")
	}
	// 刚失败过（5 分钟内）就别再打酷宅：密码错时每 30 秒登录一轮会被封 IP
	if prevErr != nil && time.Since(failAt) < 5*time.Minute {
		return prevErr
	}
	var last error
	if hasRT {
		if last = c.refreshToken(); last == nil {
			return nil
		}
	}
	if hasPW {
		if err := c.Login(); err != nil {
			if last != nil {
				last = fmt.Errorf("%v；重新登录也失败: %v", last, err)
			} else {
				last = err
			}
		} else {
			return nil
		}
	}
	if last == nil {
		last = errors.New("易微联令牌已失效，且没有可用的刷新令牌或密码：请到设置页重新登录")
	}
	c.mu.Lock()
	c.recoverErr, c.recoverFailAt = last, time.Now()
	c.err = last.Error()
	c.mu.Unlock()
	return last
}

// Maintain 由 server 每小时调一次：没登录就补登录；token 年龄超过 20 天就续期。
func (c *Client) Maintain() error {
	if err := c.Ensure(); err != nil {
		return err
	}
	c.recoverMu.Lock()
	defer c.recoverMu.Unlock()
	c.mu.Lock()
	issuedAt, hasRT := c.issuedAt, c.rt != ""
	c.mu.Unlock()
	if hasRT && (issuedAt.IsZero() || time.Since(issuedAt) > refreshAfter) {
		return c.refreshToken()
	}
	return nil
}

// Ensure 保证有一个 token；没有就按 refresh → 密码 的顺序补。
// 注意：必须在释放 recoverMu 之后再调 ensureAPIKey()，否则 ensureAPIKey 撞到 401/402
// 进 recover() 会自锁死。
func (c *Client) Ensure() error {
	c.mu.Lock()
	ok := c.token != ""
	c.mu.Unlock()
	if ok {
		return nil
	}
	if err := c.ensureTokenLocked(); err != nil {
		return err
	}
	return c.ensureAPIKey()
}

func (c *Client) ensureTokenLocked() error {
	c.recoverMu.Lock()
	defer c.recoverMu.Unlock()
	c.mu.Lock()
	ok := c.token != ""
	blocked := c.recoverBlocked
	prevErr := c.recoverErr
	failAt := c.recoverFailAt
	c.mu.Unlock()
	if ok {
		return nil
	}
	if blocked {
		if prevErr != nil {
			return prevErr
		}
		return errors.New("易微联凭据不可用，请到设置页检查账号或密码")
	}
	if prevErr != nil && time.Since(failAt) < 5*time.Minute {
		return prevErr
	}
	if err := c.Login(); err != nil {
		c.mu.Lock()
		c.recoverErr, c.recoverFailAt = err, time.Now()
		c.mu.Unlock()
		return err
	}
	return nil
}

// ensureAPIKey 补用户 apikey（旧版本升级时库里没有；WebSocket 握手必需）。
func (c *Client) ensureAPIKey() error {
	c.mu.Lock()
	need := c.apiKey == "" && c.token != ""
	c.mu.Unlock()
	if !need {
		return nil
	}
	var prof struct {
		User struct {
			APIKey string `json:"apikey"`
		} `json:"user"`
		Region string `json:"region"`
	}
	if err := c.call(http.MethodGet, "/v2/user/profile", nil, &prof); err != nil {
		return err
	}
	c.mu.Lock()
	c.apiKey = prof.User.APIKey
	if rc := regionCode(prof.Region); prof.Region != "" {
		c.region = rc
		c.host = hostFor(rc)
	}
	c.mu.Unlock()
	if c.apiKey != "" {
		c.applyTokens(c.Tokens())
	}
	return nil
}

func codeOf(err error) int {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Code
	}
	return 0
}

type loginResp struct {
	Error int    `json:"error"`
	Msg   string `json:"msg"`
	Data  struct {
		At     string `json:"at"`
		Rt     string `json:"rt"`
		APIKey string `json:"apikey"`
		Region string `json:"region"`
		User   struct {
			APIKey string `json:"apikey"`
		} `json:"user"`
	} `json:"data"`
}

func parseLogin(body []byte) (loginResp, string) {
	var parsed loginResp
	_ = json.Unmarshal(body, &parsed)
	return parsed, string(body)
}

func loginErr(code int, msg, raw string) string {
	// 400 是"参数不对"的统称：酷宅的 msg 才说明缺了什么，必须带出来
	if code == 400 && strings.TrimSpace(msg) != "" {
		return "请求参数不对（" + strings.TrimSpace(msg) + "）——手机号请填 11 位或带 +86，密码为易微联 App 的登录密码"
	}
	hint := map[int]string{
		10001: "登录已过期，重新填一次密码",
		10003: "账号不存在，确认是易微联 App 里那一套手机号/邮箱",
		10004: "账号不在当前地区，已自动改区重试仍失败",
		10005: "密码不对",
		10014: "账号或密码不对——请到设置页重新输入易微联 App 的登录密码",
		10024: "密码错误次数过多，账号被酷宅临时锁定（通常 30 分钟左右自动解锁）。请先确认密码正确，再到设置页重新保存；期间系统不会再自动尝试登录",
		407:   "这个 APPID 不允许账号密码登录",
		401:   "签名失败，检查 APPSECRET 或把高级项留空",
		400:   "请求参数不对，手机号请填 11 位或带 +86",
	}
	if h, ok := hint[code]; ok && !(code == 400 && strings.TrimSpace(msg) != "") {
		return h
	}
	if msg != "" {
		return msg
	}
	return truncate(raw, 200)
}

// ---- REST ----

// call 发一个带鉴权的 REST 请求；撞到 401/402/406 走一次恢复链后重试一次。
func (c *Client) call(method, path string, body any, out any) error {
	dead, err := c.once(method, path, body, out)
	var ae *APIError
	if err == nil || !errors.As(err, &ae) || !ae.Auth() {
		return err
	}
	if rerr := c.recover(dead); rerr != nil {
		return rerr
	}
	_, err = c.once(method, path, body, out)
	return err
}

func (c *Client) once(method, path string, body any, out any) (string, error) {
	c.mu.Lock()
	host, token, appid := c.host, c.token, c.cfg.AppID
	c.mu.Unlock()
	if token == "" {
		return "", errNotLoggedIn
	}
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, host+path, rd)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-CK-Appid", appid)
	res, err := httpClient.Do(req)
	if err != nil {
		return token, err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var env struct {
		Error int             `json:"error"`
		Msg   string          `json:"msg"`
		Data  json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		if res.StatusCode == http.StatusTooManyRequests {
			return token, &APIError{Code: 429}
		}
		return token, fmt.Errorf("易微联返回了无法解析的内容(HTTP %d): %s", res.StatusCode, truncate(string(raw), 120))
	}
	if env.Error != 0 {
		return token, &APIError{Code: env.Error, Msg: env.Msg, Raw: truncate(string(raw), 300)}
	}
	if out != nil && len(env.Data) > 0 && string(env.Data) != "null" {
		_ = json.Unmarshal(env.Data, out)
	}
	return token, nil
}

// ---- 设备 / 通道 ----

// Channel is one controllable outlet. A 三联继电器 becomes three rows.
type Channel struct {
	ID       string `json:"id"`
	DeviceID string `json:"device_id"`
	Outlet   *int   `json:"outlet"`
	Name     string `json:"name"`
	Device   string `json:"device"`
	Online   bool   `json:"online"`
	On       *bool  `json:"on"`
	UIID     int    `json:"uiid"`
	Model    string `json:"model"`
	Channels int    `json:"channels"`
}

// Devices 返回通道列表：优先用缓存（REST 快照 + WebSocket 推送合并），缓存为空才拉云端。
func (c *Client) Devices() ([]Channel, error) {
	if ch := c.CachedChannels(); len(ch) > 0 {
		return ch, nil
	}
	return c.ReloadDevices()
}

// ReloadDevices 强制从云端重拉一次全量快照（登录后 / WebSocket 重连后各一次）。
func (c *Client) ReloadDevices() ([]Channel, error) {
	if err := c.Ensure(); err != nil {
		return nil, err
	}
	var data struct {
		ThingList []struct {
			ItemType int            `json:"itemType"`
			ItemData map[string]any `json:"itemData"`
		} `json:"thingList"`
	}
	if err := c.call(http.MethodGet, "/v2/device/thing?num=0", nil, &data); err != nil {
		c.markErr(err)
		return nil, err
	}
	items := map[string]map[string]any{}
	for _, it := range data.ThingList {
		id := str(it.ItemData["deviceid"])
		if id == "" {
			continue
		}
		items[id] = it.ItemData
	}
	c.mu.Lock()
	c.devices = items
	c.devicesAt = time.Now()
	c.mu.Unlock()
	c.markOK()
	return c.CachedChannels(), nil
}

// CachedChannels 只读内存缓存，不发任何网络请求（机台页轮询用）。
func (c *Client) CachedChannels() []Channel {
	c.mu.Lock()
	items := make([]map[string]any, 0, len(c.devices))
	for _, it := range c.devices {
		items = append(items, it)
	}
	c.mu.Unlock()
	out := []Channel{}
	for _, item := range items {
		out = append(out, expandDevice(item)...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Device != out[j].Device {
			return out[i].Device < out[j].Device
		}
		return channelIndex(out[i]) < channelIndex(out[j])
	})
	return out
}

func channelIndex(ch Channel) int {
	if ch.Outlet != nil {
		return *ch.Outlet
	}
	return -1
}

// Channel 按绑定 ref（deviceid 或 deviceid:outlet）查缓存里的通道状态。
func (c *Client) Channel(ref string) (Channel, bool) {
	id, outlet, err := parseRef(ref)
	if err != nil {
		return Channel{}, false
	}
	c.mu.Lock()
	item := c.devices[id]
	c.mu.Unlock()
	if item == nil {
		return Channel{}, false
	}
	for _, ch := range expandDevice(item) {
		if outlet == nil {
			if ch.Outlet == nil || channelCount(ch.UIID, itemParams(item)) == 1 {
				return ch, true
			}
			// 绑定没带通道号但设备是多联：按通道 1 处理，UI 会提示改绑
			if ch.Outlet != nil && *ch.Outlet == 0 {
				return ch, true
			}
			continue
		}
		if ch.Outlet != nil && *ch.Outlet == *outlet {
			return ch, true
		}
	}
	return Channel{}, false
}

func itemParams(item map[string]any) map[string]any {
	params, _ := item["params"].(map[string]any)
	if params == nil {
		return map[string]any{}
	}
	return params
}

func chanKey(id string, outlet *int) string {
	if outlet != nil {
		return fmt.Sprintf("%s:%d", id, *outlet)
	}
	return id
}

// ExternalChangeAt 返回该通道（或单路设备）最近一次"不是本系统触发"的开关变化时间（App 手动 / 物理键）。
func (c *Client) ExternalChangeAt(ref string) (time.Time, bool) {
	id, outlet, err := parseRef(ref)
	if err != nil {
		return time.Time{}, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if t, ok := c.extChange[chanKey(id, outlet)]; ok {
		return t, true
	}
	if outlet == nil {
		if t, ok := c.extChange[id+":0"]; ok {
			return t, true
		}
	}
	t, ok := c.extChange[id]
	return t, ok
}

// MarkManual 把刚刚的一次网页手动开关记为"人工覆盖"，自动化在覆盖窗口内不抢回该通道。
func (c *Client) MarkManual(ref string) {
	id, outlet, err := parseRef(ref)
	if err != nil {
		return
	}
	c.mu.Lock()
	c.extChange[chanKey(id, outlet)] = time.Now()
	c.mu.Unlock()
}

func expandDevice(item map[string]any) []Channel {
	id := str(item["deviceid"])
	if id == "" {
		return nil
	}
	name := str(item["name"])
	if name == "" {
		name = id
	}
	online, _ := item["online"].(bool)
	uiid := asInt(deep(item, "extra", "uiid"))
	if uiid == 0 {
		uiid = asInt(item["uiid"])
	}
	model := str(item["productModel"])
	params := itemParams(item)
	chNames := channelNames(item)
	n := channelCount(uiid, params)
	if n <= 1 {
		on := switchOn(params, -1)
		return []Channel{{
			ID: id, DeviceID: id, Name: name, Device: name, Online: online, On: on,
			UIID: uiid, Model: model, Channels: 1,
		}}
	}
	var out []Channel
	for i := 0; i < n; i++ {
		outlet := i
		label := fmt.Sprintf("%s · 通道%d", name, i+1)
		if extra := chNames[strconv.Itoa(i)]; extra != "" {
			label += " " + extra
		}
		on := switchOn(params, i)
		out = append(out, Channel{
			ID: fmt.Sprintf("%s:%d", id, i), DeviceID: id, Outlet: &outlet,
			Name: label, Device: name, Online: online, On: on, UIID: uiid, Model: model, Channels: n,
		})
	}
	return out
}

func channelNames(item map[string]any) map[string]string {
	out := map[string]string{}
	tags, _ := item["tags"].(map[string]any)
	if tags == nil {
		return out
	}
	for _, key := range []string{"ck_channel_name", "channelName"} {
		raw, ok := tags[key]
		if !ok {
			continue
		}
		switch t := raw.(type) {
		case map[string]any:
			for k, v := range t {
				if s := str(v); s != "" {
					out[k] = s
				}
			}
		case string:
			var m map[string]any
			if json.Unmarshal([]byte(t), &m) == nil {
				for k, v := range m {
					if s := str(v); s != "" {
						out[k] = s
					}
				}
			}
		}
	}
	return out
}

func channelCount(uiid int, params map[string]any) int {
	if raw, ok := params["switches"].([]any); ok && len(raw) > 0 {
		return len(raw)
	}
	switch uiid {
	case 2, 3, 4:
		return uiid
	case 7:
		return 2
	case 8:
		return 3
	case 9:
		return 4
	case 126, 165:
		return 2
	case 161, 162, 163:
		return uiid - 160
	case 174:
		return 1
	case 175:
		return 2
	case 176:
		return 3
	case 177:
		return 4
	default:
		return 1
	}
}

func switchOn(params map[string]any, outlet int) *bool {
	if outlet < 0 {
		if s := str(params["switch"]); s == "on" || s == "off" {
			v := s == "on"
			return &v
		}
		return nil
	}
	raw, ok := params["switches"].([]any)
	if !ok {
		return nil
	}
	for _, it := range raw {
		m, _ := it.(map[string]any)
		if m == nil {
			continue
		}
		if asInt(m["outlet"]) == outlet {
			if s := str(m["switch"]); s == "on" || s == "off" {
				v := s == "on"
				return &v
			}
		}
	}
	return nil
}

// Switch 开/关一个通道。优先走 WebSocket（等服务端回执：0 成功 / 503 离线 / 504 无响应），
// 实时连接没建立时回退 REST。
func (c *Client) Switch(ref string, on bool) error {
	deviceID, outlet, err := parseRef(ref)
	if err != nil {
		return err
	}
	if err := c.Ensure(); err != nil {
		return err
	}
	state := "off"
	if on {
		state = "on"
	}
	var params map[string]any
	if outlet == nil {
		params = map[string]any{"switch": state}
	} else {
		params = map[string]any{
			"switches": []map[string]any{{"outlet": *outlet, "switch": state}},
		}
	}
	c.mu.Lock()
	c.selfPend[chanKey(deviceID, outlet)] = time.Now()
	c.mu.Unlock()

	if c.ws.connected() {
		err := c.wsUpdate(deviceID, params)
		var ae *APIError
		if err == nil {
			// 酷宅 2026-12 实测不再给第三方 APPID 的连接推送 update（见 ws.go）：
			// 自己下发成功后 1 秒主动 query 一次，把真实状态拉回缓存
			go func() {
				time.Sleep(time.Second)
				_ = c.wsQuery(deviceID)
			}()
			c.markOK()
			return nil
		}
		if errors.Is(err, errWSDown) {
			log.Printf("ewelink ws 不可用，回退 REST: %v", err)
		} else if errors.As(err, &ae) && ae.Auth() {
			if rerr := c.recover(c.tokenString()); rerr != nil {
				c.markErr(rerr)
				return rerr
			}
			if err2 := c.wsUpdate(deviceID, params); err2 == nil {
				c.markOK()
				return nil
			} else if !errors.Is(err2, errWSDown) {
				c.markErr(err2)
				return err2
			}
		} else {
			c.markErr(err)
			return err
		}
	}
	if err := c.call(http.MethodPost, "/v2/device/thing/status", map[string]any{"type": 1, "id": deviceID, "params": params}, nil); err != nil {
		c.markErr(err)
		return err
	}
	c.markOK()
	return nil
}

// RefreshState 对绑定过的设备逐个发 WS query 拉真实状态（1 条消息/设备，不走 HTTP）。
// 酷宅目前不向我们的实时连接推送 update，所以外部改动（App / 物理键）靠这个每 20 秒同步一次；
// 结果与缓存不一致且不是我们刚下发的，会记为"外部变化"（自动化让路窗口据此生效）。
func (c *Client) RefreshState(refs []string) {
	if !c.ws.connected() {
		return
	}
	seen := map[string]bool{}
	for _, ref := range refs {
		id, _, err := parseRef(ref)
		if err != nil || seen[id] {
			continue
		}
		seen[id] = true
		if err := c.wsQuery(id); err != nil {
			var ae *APIError
			if errors.As(err, &ae) && ae.Auth() {
				_ = c.recover(c.tokenString())
				return
			}
		}
	}
}

func (c *Client) tokenString() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.token
}

func (c *Client) hostString() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.host
}

func (c *Client) deviceAPIKey(deviceID string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if k := str(c.devices[deviceID]["apikey"]); k != "" {
		return k
	}
	return c.apiKey
}

func (c *Client) markOK() {
	c.mu.Lock()
	c.lastOK = time.Now()
	c.err = ""
	c.mu.Unlock()
}

func (c *Client) markErr(err error) {
	c.mu.Lock()
	c.err = err.Error()
	c.mu.Unlock()
}

func (c *Client) clearErr() {
	c.mu.Lock()
	c.err = ""
	c.mu.Unlock()
}

func (c *Client) isSelfPendingLocked(deviceID string, outlet *int) bool {
	if outlet != nil {
		if t, ok := c.selfPend[chanKey(deviceID, outlet)]; ok && time.Since(t) <= 15*time.Second {
			return true
		}
	}
	if t, ok := c.selfPend[deviceID]; ok && time.Since(t) <= 15*time.Second {
		return true
	}
	return false
}

func asSwitchSlice(v any) ([]map[string]any, bool) {
	switch s := v.(type) {
	case []any:
		out := make([]map[string]any, 0, len(s))
		for _, elem := range s {
			if m, ok := elem.(map[string]any); ok {
				cp := make(map[string]any, len(m))
				for k, val := range m {
					cp[k] = val
				}
				out = append(out, cp)
			}
		}
		return out, true
	case []map[string]any:
		out := make([]map[string]any, 0, len(s))
		for _, m := range s {
			cp := make(map[string]any, len(m))
			for k, val := range m {
				cp[k] = val
			}
			out = append(out, cp)
		}
		return out, true
	default:
		return nil, false
	}
}

// mergeParams 把推送/查询回来的 params 合并进设备缓存。
// pushed=true 表示是设备主动上报：如果不是本系统刚下发的结果，就按具体通道记为"外部变化"。
// 对多联设备的 switches 数组按 outlet 增量合并，避免单通道部分推送把三联覆盖成单路。
func (c *Client) mergeParams(deviceID string, params map[string]any, pushed bool) {
	if deviceID == "" || len(params) == 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	item := c.devices[deviceID]
	if item == nil {
		item = map[string]any{"deviceid": deviceID}
		c.devices[deviceID] = item
	}
	cur := itemParams(item)
	if item["params"] == nil {
		item["params"] = cur
	}
	now := time.Now()
	for k, v := range params {
		if k == "switches" {
			incoming, ok := asSwitchSlice(v)
			if !ok {
				cur[k] = v
				continue
			}
			existing, _ := asSwitchSlice(cur["switches"])
			byOutlet := map[int]int{}
			merged := make([]any, 0, max(len(existing), len(incoming)))
			for i, em := range existing {
				byOutlet[asInt(em["outlet"])] = i
				merged = append(merged, em)
			}
			for _, im := range incoming {
				outIdx := asInt(im["outlet"])
				newSw := str(im["switch"])
				if pos, found := byOutlet[outIdx]; found {
					em := merged[pos].(map[string]any)
					oldSw := str(em["switch"])
					for fk, fv := range im {
						em[fk] = fv
					}
					if pushed && newSw != "" && oldSw != newSw && !c.isSelfPendingLocked(deviceID, &outIdx) {
						c.extChange[chanKey(deviceID, &outIdx)] = now
					}
				} else {
					byOutlet[outIdx] = len(merged)
					merged = append(merged, im)
					if pushed && len(existing) > 0 && newSw != "" && !c.isSelfPendingLocked(deviceID, &outIdx) {
						c.extChange[chanKey(deviceID, &outIdx)] = now
					}
				}
			}
			cur["switches"] = merged
			continue
		}
		if k == "switch" {
			if pushed && !reflect.DeepEqual(cur[k], v) && !c.isSelfPendingLocked(deviceID, nil) {
				c.extChange[deviceID] = now
			}
		}
		cur[k] = v
	}
	item["ts_push"] = now.Unix()
}

func (c *Client) setOnline(deviceID string, online bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item := c.devices[deviceID]
	if item == nil {
		item = map[string]any{"deviceid": deviceID}
		c.devices[deviceID] = item
	}
	item["online"] = online
	item["ts_push"] = time.Now().Unix()
}

func parseRef(ref string) (string, *int, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return "", nil, fmt.Errorf("未绑定设备")
	}
	id, rest, ok := strings.Cut(ref, ":")
	if !ok {
		return ref, nil, nil
	}
	n, err := strconv.Atoi(rest)
	if err != nil || n < 0 || n > 15 {
		return "", nil, fmt.Errorf("通道编号不对: %s（三联请用 deviceid:0 / :1 / :2）", ref)
	}
	return id, &n, nil
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

func isCommunity(appID string) bool {
	for _, a := range communityApps {
		if a[0] == appID {
			return true
		}
	}
	return appID == ""
}

func sign(body []byte, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return base64.StdEncoding.EncodeToString(mac.Sum(nil))
}

func nonce(n int) string {
	const letters = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%08x", time.Now().UnixNano())[:n]
	}
	for i := range b {
		b[i] = letters[int(b[i])%len(letters)]
	}
	return string(b)
}

func normalizePhone(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "+") {
		return s
	}
	var digits strings.Builder
	for _, r := range s {
		if unicode.IsDigit(r) {
			digits.WriteRune(r)
		}
	}
	d := digits.String()
	if strings.HasPrefix(d, "86") && len(d) >= 13 {
		return "+" + d
	}
	if len(d) == 11 && strings.HasPrefix(d, "1") {
		return "+86" + d
	}
	if d != "" {
		return "+" + d
	}
	return s
}

func asInt(v any) int {
	switch t := v.(type) {
	case float64:
		return int(t)
	case int:
		return t
	case int64:
		return int(t)
	case json.Number:
		n, _ := t.Int64()
		return int(n)
	case string:
		n, _ := strconv.Atoi(t)
		return n
	default:
		return 0
	}
}

func str(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case fmt.Stringer:
		return t.String()
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return ""
	}
}

func deep(m map[string]any, keys ...string) any {
	var cur any = m
	for _, k := range keys {
		obj, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		cur = obj[k]
	}
	return cur
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
