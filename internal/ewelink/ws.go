package ewelink

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// wsState 保存实时连接与"等待回执"表。锁只保护 conn / waiters / fails，
// 绝不在持锁时回调 Client（避免与 Client.mu 形成锁序环）。
type wsState struct {
	mu        sync.Mutex
	conn      *websocket.Conn
	waiters   map[string]chan wsResp
	writes    sync.Mutex // gorilla 要求同一时刻只有一个写者
	started   sync.Once
	closeOnce sync.Once
	stopCh    chan struct{}
	fails     int
	// 本轮断开开始的时刻（连接成功清零）；界面用它决定何时提示"实时连接断开"
	downSince time.Time
}

type wsResp struct {
	Error  int
	Params map[string]any
}

// wsMsg 是服务端推过来的一条消息：回执（无 action，带 sequence）、
// 设备状态推送（action=update）、上下线（action=sysmsg）、握手应答（带 config）。
type wsMsg struct {
	Action   string          `json:"action"`
	Error    int             `json:"error"`
	Sequence string          `json:"sequence"`
	DeviceID string          `json:"deviceid"`
	Params   json.RawMessage `json:"params"`
	Config   struct {
		Hb         int `json:"hb"`
		HbInterval int `json:"hbInterval"`
	} `json:"config"`
}

func (m *wsMsg) params() map[string]any {
	if len(m.Params) == 0 || m.Params[0] != '{' {
		return nil
	}
	var out map[string]any
	if json.Unmarshal(m.Params, &out) != nil {
		return nil
	}
	return out
}

func newWSState() *wsState {
	return &wsState{
		waiters:   map[string]chan wsResp{},
		downSince: time.Now(),
		stopCh:    make(chan struct{}),
	}
}

func (w *wsState) start(run func()) {
	w.started.Do(func() { go run() })
}

func (w *wsState) stopped() bool {
	select {
	case <-w.stopCh:
		return true
	default:
		return false
	}
}

func (w *wsState) sleep(d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-w.stopCh:
		return false
	case <-t.C:
		return true
	}
}

func (w *wsState) dropCurrent() {
	w.mu.Lock()
	conn := w.conn
	w.conn = nil
	if conn != nil && w.downSince.IsZero() {
		w.downSince = time.Now()
	}
	w.mu.Unlock()
	if conn != nil {
		_ = conn.Close()
	}
}

func (w *wsState) close() {
	w.closeOnce.Do(func() { close(w.stopCh) })
	w.dropCurrent()
}

func (w *wsState) connected() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.conn != nil
}

// downSeconds 距实时连接断开过了多少秒；连着返回 0。
func (w *wsState) downSeconds() int {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.conn != nil || w.downSince.IsZero() {
		return 0
	}
	return int(time.Since(w.downSince).Seconds())
}

func (w *wsState) write(conn *websocket.Conn, v any) error {
	w.writes.Lock()
	defer w.writes.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if s, ok := v.(string); ok {
		return conn.WriteMessage(websocket.TextMessage, []byte(s))
	}
	return conn.WriteJSON(v)
}

func (w *wsState) deliver(seq string, r wsResp) {
	w.mu.Lock()
	ch := w.waiters[seq]
	delete(w.waiters, seq)
	w.mu.Unlock()
	if ch != nil {
		ch <- r
	}
}

// drop 在写入失败后把连接标记为断开并强制关闭，让读循环立刻退出触发重连。
func (w *wsState) drop(conn *websocket.Conn) {
	w.mu.Lock()
	if w.conn == conn {
		w.conn = nil
	}
	w.mu.Unlock()
	_ = conn.Close()
}

// wsBackoff: 15s 30s 1m 2m 4m 8m 16m 32m 64m。
// 官方明确不允许短时间反复 userOnline（会封 IP），所以失败越多退避越长。
func wsBackoff(fails int) time.Duration {
	if fails < 1 {
		fails = 1
	}
	return 15 * time.Second * time.Duration(1<<uint(min(fails-1, 8)))
}

func wsSequence() string {
	return strconv.FormatInt(time.Now().UnixNano()/1000, 10)
}

// wsRun 常驻：没 token 就等；有 token 就建一条实时连接，断了按退避重连。
func (c *Client) wsRun() {
	for {
		if c.ws.stopped() {
			return
		}
		c.mu.Lock()
		token, apiKey, appid, region := c.token, c.apiKey, c.cfg.AppID, c.region
		c.mu.Unlock()
		if token == "" {
			if !c.ws.sleep(15 * time.Second) {
				return
			}
			continue
		}
		var err error
		if apiKey == "" {
			if err = c.ensureAPIKey(); err != nil {
				log.Printf("ewelink ws 补取用户 apikey 失败: %v", err)
				token = "" // 走统一的退避，不立刻重试
			}
		}
		if err == nil && token != "" {
			err = c.wsSession(region, token, apiKey, appid)
			if c.ws.stopped() {
				return
			}
			c.ws.mu.Lock()
			c.ws.fails++
			fails := c.ws.fails
			if c.ws.downSince.IsZero() {
				c.ws.downSince = time.Now()
			}
			c.ws.mu.Unlock()
			delay := wsBackoff(fails)
			var ae *APIError
			if errors.As(err, &ae) && ae.Auth() {
				// 握手 / 分发阶段鉴权失败：走恢复链，续上了就很快重连
				if rerr := c.recover(token); rerr != nil {
					log.Printf("ewelink ws 鉴权失败且恢复未成功: %v", rerr)
					if delay < time.Minute {
						delay = time.Minute
					}
				} else {
					delay = 5 * time.Second
				}
			}
			log.Printf("ewelink 实时连接断开: %v；%v 后重连", err, delay)
			if !c.ws.sleep(delay) {
				return
			}
			continue
		}
		// 补 apikey 失败：按同样的退避节奏重试
		c.ws.mu.Lock()
		c.ws.fails++
		fails := c.ws.fails
		c.ws.mu.Unlock()
		delay := wsBackoff(fails)
		if delay < time.Minute {
			delay = time.Minute
		}
		log.Printf("ewelink 实时连接等待凭据恢复: %v；%v 后重试", err, delay)
		if !c.ws.sleep(delay) {
			return
		}
	}
}

// wsSession 建立一条实时连接并一直读到断开为止：
// dispatch/app 取地址 → wss 握手 userOnline → 心跳 → 读推送。
func (c *Client) wsSession(region, token, apiKey, appid string) error {
	// 1. 向分发接口要实时连接地址
	req, _ := http.NewRequest(http.MethodGet, dispatchFor(region), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("X-CK-Appid", appid)
	res, err := httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("dispatch: %w", err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode == http.StatusTooManyRequests {
		return &APIError{Code: 429}
	}
	var disp struct {
		Error  int    `json:"error"`
		Msg    string `json:"msg"`
		Domain string `json:"domain"`
		Port   int    `json:"port"`
		IP     string `json:"ip"`
	}
	if err := json.Unmarshal(body, &disp); err != nil {
		return fmt.Errorf("dispatch 返回无法解析(HTTP %d): %s", res.StatusCode, truncate(string(body), 120))
	}
	if disp.Error != 0 {
		return &APIError{Code: disp.Error, Msg: disp.Msg}
	}
	host := disp.Domain
	if host == "" {
		host = disp.IP
	}
	if host == "" || disp.Port == 0 {
		return fmt.Errorf("dispatch 没给连接地址: %s", truncate(string(body), 120))
	}

	// 2. 建连 + 握手
	url := fmt.Sprintf("wss://%s:%d/api/ws", host, disp.Port)
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, _, err := dialer.Dial(url, http.Header{
		"Authorization": {"Bearer " + token},
		"X-CK-Appid":    {appid},
	})
	if err != nil {
		return fmt.Errorf("ws dial: %w", err)
	}
	defer conn.Close()
	ts := time.Now()
	seq := wsSequence()
	handshake := map[string]any{
		"action": "userOnline", "version": 8, "ts": ts.Unix(), "at": token,
		"userAgent": "app", "apikey": apiKey, "appid": appid, "nonce": nonce(8), "sequence": seq,
	}
	if err := c.ws.write(conn, handshake); err != nil {
		return fmt.Errorf("ws 握手发送: %w", err)
	}
	// 握手应答：无 action、error=0、带 config（或 sequence 相同）。期间到达的推送照常处理。
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	var hbOn bool
	var hbInterval int
	for {
		mt, data, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("ws 握手读取: %w", err)
		}
		if mt != websocket.TextMessage && mt != websocket.BinaryMessage {
			continue
		}
		if strings.TrimSpace(string(data)) == "pong" {
			continue
		}
		var m wsMsg
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		if m.Action != "" {
			c.handleWS(m)
			continue
		}
		if m.Error != 0 {
			return &APIError{Code: m.Error, Msg: "userOnline handshake"}
		}
		if m.Sequence == seq || m.Config.Hb != 0 || m.Config.HbInterval != 0 {
			hbOn, hbInterval = m.Config.Hb != 0, m.Config.HbInterval
			break
		}
	}

	// 3. 标记在线、重置退避
	c.ws.mu.Lock()
	c.ws.conn = conn
	c.ws.fails = 0
	c.ws.downSince = time.Time{}
	c.ws.mu.Unlock()
	defer c.ws.drop(conn)
	c.clearErr()
	if hbInterval <= 0 {
		hbInterval = 90
	}
	log.Printf("ewelink 实时连接已建立（%s，心跳=%v，间隔 %ds）", host, hbOn, hbInterval+7)

	// 4. 心跳：文本 "ping"，服务端回 "pong"（按官方要求 hbInterval+7 秒）
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		t := time.NewTicker(time.Duration(hbInterval+7) * time.Second)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				if err := c.ws.write(conn, "ping"); err != nil {
					c.ws.drop(conn)
					return
				}
			}
		}
	}()

	// 5. 连上后重拉一次全量快照（最新状态 + 各设备 apikey），之后靠推送
	if _, err := c.ReloadDevices(); err != nil {
		log.Printf("ewelink 重拉设备列表失败: %v", err)
	}

	// 6. 读循环：任何 pong / 推送都刷新空闲截止
	idle := time.Duration(3*hbInterval+60) * time.Second
	for {
		_ = conn.SetReadDeadline(time.Now().Add(idle))
		mt, data, err := conn.ReadMessage()
		if err != nil {
			return fmt.Errorf("ws read: %w", err)
		}
		if mt != websocket.TextMessage && mt != websocket.BinaryMessage {
			continue
		}
		if strings.TrimSpace(string(data)) == "pong" {
			continue
		}
		var m wsMsg
		if json.Unmarshal(data, &m) != nil {
			log.Printf("ewelink ws 无法解析的消息: %s", truncate(string(data), 160))
			continue
		}
		c.handleWS(m)
	}
}

func (c *Client) handleWS(m wsMsg) {
	p := m.params()
	paramsPreview := truncate(string(m.Params), 160)
	switch {
	case m.Action == "":
		if m.Sequence != "" {
			c.ws.deliver(m.Sequence, wsResp{Error: m.Error, Params: m.params()})
		}
		if m.DeviceID != "" && p != nil {
			log.Printf("ewelink ws 查询结果 device=%s error=%d", m.DeviceID, m.Error)
			c.mergeParams(m.DeviceID, p, false)
		}
	case m.Action == "update":
		log.Printf("ewelink ws 推送 update device=%s params=%s", m.DeviceID, paramsPreview)
		if m.DeviceID != "" && p != nil {
			c.mergeParams(m.DeviceID, p, true)
		}
	case m.Action == "sysmsg":
		log.Printf("ewelink ws 推送 sysmsg device=%s params=%s", m.DeviceID, paramsPreview)
		if m.DeviceID != "" && p != nil {
			if on, ok := p["online"].(bool); ok {
				c.setOnline(m.DeviceID, on)
			}
		}
	default:
		// notify / reportSubDevice / subDevice 等目前没用，只记动作名便于排查
		log.Printf("ewelink ws 其他消息 action=%q device=%s params=%s", m.Action, m.DeviceID, paramsPreview)
	}
}

// wsUpdate 通过实时连接下发状态并等待回执（0 成功 / 503 离线 / 504 无响应）。
func (c *Client) wsUpdate(deviceID string, params map[string]any) error {
	c.mu.Lock()
	self := c.apiKey
	c.mu.Unlock()
	payload := map[string]any{
		"action": "update", "apikey": c.deviceAPIKey(deviceID), "selfApikey": self,
		"deviceid": deviceID, "params": params, "userAgent": "app", "sequence": wsSequence(),
	}
	_, err := c.wsSend(payload, 5*time.Second)
	return err
}

// wsQuery 查询单台设备的当前状态并合并进缓存。
func (c *Client) wsQuery(deviceID string) error {
	c.mu.Lock()
	self := c.apiKey
	c.mu.Unlock()
	payload := map[string]any{
		"action": "query", "apikey": c.deviceAPIKey(deviceID), "selfApikey": self,
		"deviceid": deviceID, "params": []string{}, "userAgent": "app", "sequence": wsSequence(),
	}
	resp, err := c.wsSend(payload, 5*time.Second)
	if err != nil {
		return err
	}
	// 当作"可能是外部改动"合并：与本系统刚下发的结果区分靠 selfPend
	c.mergeParams(deviceID, resp.Params, true)
	return nil
}

func (c *Client) wsSend(payload map[string]any, timeout time.Duration) (wsResp, error) {
	seq, _ := payload["sequence"].(string)
	c.ws.mu.Lock()
	conn := c.ws.conn
	if conn == nil {
		c.ws.mu.Unlock()
		return wsResp{}, errWSDown
	}
	ch := make(chan wsResp, 1)
	c.ws.waiters[seq] = ch
	c.ws.mu.Unlock()
	defer func() {
		c.ws.mu.Lock()
		delete(c.ws.waiters, seq)
		c.ws.mu.Unlock()
	}()
	if err := c.ws.write(conn, payload); err != nil {
		c.ws.drop(conn)
		return wsResp{}, errWSDown
	}
	select {
	case r := <-ch:
		if r.Error != 0 {
			return r, &APIError{Code: r.Error}
		}
		return r, nil
	case <-time.After(timeout):
		return wsResp{}, &APIError{Code: 504, Msg: "timeout"}
	}
}
