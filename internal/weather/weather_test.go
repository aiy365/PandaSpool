package weather

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestCurrentUsesCache(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if r.URL.Path == "/v1/forecast" {
			if r.URL.Query().Get("latitude") != "22.5455" {
				t.Fatalf("latitude: %s", r.URL.Query().Get("latitude"))
			}
			_, _ = w.Write([]byte(`{"current":{"time":"2026-12-22T12:15","interval":900,"temperature_2m":17.9}}`))
			return
		}
		t.Fatalf("unexpected path %s", r.URL.Path)
	}))
	defer srv.Close()
	old := forecastURL
	forecastURL = srv.URL + "/v1/forecast"
	defer func() { forecastURL = old }()

	c := New()
	c.http = srv.Client()
	if _, _, err := c.Current(); err == nil {
		t.Fatal("未选地区应报错")
	}
	c.Configure(Place{Name: "深圳", Lat: 22.54554, Lon: 114.0683})
	for i := 0; i < 5; i++ {
		temp, _, err := c.Current()
		if err != nil || temp != 17.9 {
			t.Fatalf("temp=%v err=%v", temp, err)
		}
	}
	if hits != 1 {
		t.Fatalf("15 分钟内应只打一次接口，实际 %d", hits)
	}
	// 换地区 → 缓存清空 → 重新拉
	c.Configure(Place{Name: "深圳", Lat: 22.5455, Lon: 114.0683})
	if _, _, err := c.Current(); err != nil {
		t.Fatal(err)
	}
	if hits != 2 {
		t.Fatalf("换地区后应重新拉，实际 %d", hits)
	}
}

func TestFetchFailureKeepsRecentValue(t *testing.T) {
	var fail int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if atomic.LoadInt32(&fail) == 1 {
			http.Error(w, "boom", http.StatusBadGateway)
			return
		}
		_, _ = w.Write([]byte(`{"current":{"temperature_2m":3.5}}`))
	}))
	defer srv.Close()
	old := forecastURL
	forecastURL = srv.URL
	defer func() { forecastURL = old }()
	c := New()
	c.http = srv.Client()
	c.Configure(Place{Name: "x", Lat: 1, Lon: 1})
	if temp, _, err := c.Current(); err != nil || temp != 3.5 {
		t.Fatalf("first: %v %v", temp, err)
	}
	atomic.StoreInt32(&fail, 1)
	c.mu.Lock()
	c.fetchedAt = time.Now().Add(-time.Hour)
	c.mu.Unlock()
	// 旧值 1 小时内仍可用，且连续多次轮询（每 10 秒 automate）都应继续返回旧值
	for i := 0; i < 3; i++ {
		if temp, _, err := c.Current(); err != nil || temp != 3.5 {
			t.Fatalf("call %d should keep recent value: %v %v", i, temp, err)
		}
	}
	c.mu.Lock()
	c.at = time.Now().Add(-2 * time.Hour)
	c.mu.Unlock()
	if _, _, err := c.Current(); err == nil {
		t.Fatal("旧值过期且接口失败应报错")
	}
}

func TestSearchParsesPlaces(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name") != "深圳" {
			t.Fatalf("name: %s", r.URL.Query().Get("name"))
		}
		_, _ = w.Write([]byte(`{"results":[{"name":"深圳","latitude":22.54554,"longitude":114.0683,"country":"中国","admin1":"广东","admin2":"深圳"},{"name":"深圳","latitude":24.95,"longitude":121.01,"country":"台湾","admin1":"新竹县","admin2":""}]}`))
	}))
	defer srv.Close()
	old := geocodeURL
	geocodeURL = srv.URL
	defer func() { geocodeURL = old }()
	places, err := Search(" 深圳 ")
	if err != nil || len(places) != 2 {
		t.Fatalf("places=%+v err=%v", places, err)
	}
	if places[0].Name != "深圳" || places[0].Admin != "广东" || places[0].Country != "中国" || places[0].Lat != 22.54554 {
		t.Fatalf("place0: %+v", places[0])
	}
	if _, err := Search(""); err == nil {
		t.Fatal("空关键词应报错")
	}
}

func TestSearchHandlesHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "upstream down", http.StatusBadGateway)
	}))
	defer srv.Close()
	old := geocodeURL
	geocodeURL = srv.URL
	defer func() { geocodeURL = old }()
	if _, err := Search("北京"); err == nil {
		t.Fatal("HTTP 502 应报错")
	}
}
