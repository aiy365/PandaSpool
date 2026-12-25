package weather

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Place 是一个地区（来自 Open-Meteo 地理编码），用经纬度查天气。
type Place struct {
	Name    string  `json:"name"`
	Admin   string  `json:"admin,omitempty"`
	Country string  `json:"country,omitempty"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
}

// Client 用 Open-Meteo（免密钥）查当前气温，带 15 分钟缓存；
// 自动化每 10 秒巡检一次，不能每次都打外网。
type Client struct {
	mu               sync.Mutex
	place            Place
	temp             float64
	at               time.Time
	err              string
	fetchedAt        time.Time
	http             *http.Client
	forecastEndpoint string
}

var sharedHTTP = &http.Client{Timeout: 15 * time.Second}

const cacheTTL = 15 * time.Minute

// 接口地址是变量，单测可指到本地服务器。
var (
	geocodeURL  = "https://geocoding-api.open-meteo.com/v1/search"
	forecastURL = "https://api.open-meteo.com/v1/forecast"
)

func New() *Client { return &Client{http: sharedHTTP} }

// SetTestForecastForServerTest 供 server 层单测指向本地天气模拟服务。
func (c *Client) SetTestForecastForServerTest(endpoint, name string, lat, lon float64) {
	c.mu.Lock()
	c.forecastEndpoint = endpoint
	c.place = Place{Name: name, Lat: lat, Lon: lon}
	c.temp, c.at, c.err, c.fetchedAt = 0, time.Time{}, "", time.Time{}
	c.mu.Unlock()
}

func (c *Client) Configure(p Place) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if p.Lat == c.place.Lat && p.Lon == c.place.Lon {
		return
	}
	c.place = p
	c.temp, c.at, c.err, c.fetchedAt = 0, time.Time{}, "", time.Time{}
}

func (c *Client) Place() Place {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.place
}

func (c *Client) Configured() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.place.Lat != 0 || c.place.Lon != 0
}

// Current 返回当前气温（°C）：缓存未过期直接给，过期才联网（持锁串行，避免并发重复拉）。
func (c *Client) Current() (float64, time.Time, error) {
	return c.get(false)
}

// Refresh 强制跳过缓存拉一次（设置页"刷新"按钮）。
func (c *Client) Refresh() (float64, time.Time, error) {
	return c.get(true)
}

func (c *Client) get(force bool) (float64, time.Time, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.ConfiguredLocked() {
		return 0, time.Time{}, fmt.Errorf("未选择地区")
	}
	if !force && !c.fetchedAt.IsZero() && time.Since(c.fetchedAt) < cacheTTL {
		if c.err != "" {
			if !c.at.IsZero() && time.Since(c.at) < time.Hour {
				return c.temp, c.at, nil
			}
			return 0, c.at, fmt.Errorf("%s", c.err)
		}
		return c.temp, c.at, nil
	}
	endpoint := forecastURL
	if c.forecastEndpoint != "" {
		endpoint = c.forecastEndpoint
	}
	temp, err := fetchTempFrom(c.http, endpoint, c.place.Lat, c.place.Lon)
	c.fetchedAt = time.Now()
	if err != nil {
		// 失败时保留旧值（1 小时内还能用），只记错误
		c.err = err.Error()
		if !c.at.IsZero() && time.Since(c.at) < time.Hour {
			return c.temp, c.at, nil
		}
		return 0, c.at, err
	}
	c.temp, c.at, c.err = temp, time.Now(), ""
	return c.temp, c.at, nil
}

func (c *Client) ConfiguredLocked() bool { return c.place.Lat != 0 || c.place.Lon != 0 }

func (c *Client) Status() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]any{
		"configured": c.ConfiguredLocked(),
		"name":       c.place.Name,
		"admin":      c.place.Admin,
		"lat":        c.place.Lat,
		"lon":        c.place.Lon,
		"error":      c.err,
	}
	if !c.at.IsZero() {
		out["temp"] = c.temp
		out["updated_at"] = c.at.Unix()
	} else {
		out["temp"] = nil
		out["updated_at"] = 0
	}
	return out
}

func fetchTempFrom(hc *http.Client, endpoint string, lat, lon float64) (float64, error) {
	u := fmt.Sprintf("%s?latitude=%.4f&longitude=%.4f&current=temperature_2m&timezone=auto", endpoint, lat, lon)
	res, err := hc.Get(u)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("天气接口 HTTP %d: %s", res.StatusCode, truncate(string(body), 120))
	}
	var parsed struct {
		Current struct {
			Temp float64 `json:"temperature_2m"`
		} `json:"current"`
		Error  bool   `json:"error"`
		Reason string `json:"reason"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return 0, fmt.Errorf("天气接口返回无法解析: %s", truncate(string(body), 120))
	}
	if parsed.Error {
		return 0, fmt.Errorf("天气接口错误: %s", parsed.Reason)
	}
	return parsed.Current.Temp, nil
}

// Search 用 Open-Meteo 地理编码找地区（中文名可用，如"深圳"）。
func Search(q string) ([]Place, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, fmt.Errorf("请输入城市或地区名")
	}
	res, err := sharedHTTP.Get(geocodeURL + "?name=" + url.QueryEscape(q) + "&count=8&language=zh&format=json")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("地理编码 HTTP %d: %s", res.StatusCode, truncate(string(body), 120))
	}
	var parsed struct {
		Error   bool   `json:"error"`
		Reason  string `json:"reason"`
		Results []struct {
			Name    string  `json:"name"`
			Country string  `json:"country"`
			Admin1  string  `json:"admin1"`
			Admin2  string  `json:"admin2"`
			Lat     float64 `json:"latitude"`
			Lon     float64 `json:"longitude"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("地理编码返回无法解析: %s", truncate(string(body), 120))
	}
	if parsed.Error {
		return nil, fmt.Errorf("地理编码错误: %s", parsed.Reason)
	}
	out := []Place{}
	for _, r := range parsed.Results {
		admin := r.Admin1
		if r.Admin2 != "" && r.Admin2 != r.Name {
			admin = strings.Join(nonEmpty(r.Admin1, r.Admin2), " · ")
		}
		out = append(out, Place{Name: r.Name, Admin: admin, Country: r.Country, Lat: r.Lat, Lon: r.Lon})
	}
	return out, nil
}

func nonEmpty(parts ...string) []string {
	out := []string{}
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			out = append(out, p)
		}
	}
	return out
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
