package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"
)

var (
	wecomHTTPClient = &http.Client{Timeout: 15 * time.Second}
	wecomBaseURL    = "https://qyapi.weixin.qq.com"
)

// tickNotifications 每 10 秒巡检一次。现在只保留一个自动提醒：
// 打印结束 N 分钟（设置页可改，默认 15）后的"已完成"通知（每条任务只发一次）。
// 首层提醒与图片抓拍都已下线。
func (s *Server) tickNotifications() {
	cfg := s.st.LoadSettings()
	if cfg.Automations.WeComCorpID == "" || cfg.Automations.WeComSecret == "" {
		return
	}
	delay := cfg.Automations.NotifyDelayMinutes
	if delay <= 0 {
		delay = 15
	}

	st := s.bambu.Status()
	var endedAt time.Time
	if endStr, ok := st["print_ended_at"].(string); ok && endStr != "" {
		endedAt, _ = time.Parse(time.RFC3339, endStr)
	}

	s.mu.Lock()
	alreadyNotified := !endedAt.IsZero() && s.notifiedPrintEnd.Equal(endedAt)
	if endedAt.IsZero() || s.now().Sub(endedAt) <= time.Duration(delay)*time.Minute || alreadyNotified {
		s.mu.Unlock()
		return
	}
	s.notifiedPrintEnd = endedAt
	s.mu.Unlock()
	go s.sendWebhookNotification(fmt.Sprintf("✅ 打印任务 - 已完成 %d 分钟", delay), st)
}

// sendWebhookNotification 发企业微信应用消息（textcard，无配图）。
func (s *Server) sendWebhookNotification(title string, st map[string]any) {
	cfg := s.st.LoadSettings()
	if _, err := s.weComAccessToken(cfg); err != nil {
		log.Printf("WeCom 推送跳过（%s）: %v", title, err)
		return
	}

	desc := fmt.Sprintf("打印机状态: %v\n当前层数: %v / %v", st["gcode_state"], st["layer"], st["total_layer"])
	if sub, ok := st["subtask"].(string); ok && sub != "" {
		desc = fmt.Sprintf("任务: %s\n%s", sub, desc)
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
	if err := s.weComSend(payload); err != nil {
		log.Printf("WeCom 发送失败: %v（%s）", err, title)
	}
}

// weComSend 发企业微信应用消息（调用方负责拿 token 与拼 payload）。
func (s *Server) weComSend(payload map[string]any) error {
	cfg := s.st.LoadSettings()
	token, err := s.weComAccessToken(cfg)
	if err != nil {
		return err
	}
	b, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodPost, wecomBaseURL+"/cgi-bin/message/send?access_token="+url.QueryEscape(token), bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := wecomHTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	rb, _ := io.ReadAll(resp.Body)
	var sent struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	_ = json.Unmarshal(rb, &sent)
	if sent.ErrCode != 0 {
		return fmt.Errorf("被拒(%d): %s", sent.ErrCode, sent.ErrMsg)
	}
	if t, _ := payload["textcard"].(map[string]any); t != nil {
		log.Printf("WeCom 已发送: %v", t["title"])
	}
	return nil
}
