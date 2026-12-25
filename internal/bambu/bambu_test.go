package bambu

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPrintingFromState(t *testing.T) {
	if !PrintingFromState("RUNNING", "idle") {
		t.Fatal("running")
	}
	if !PrintingFromState("PAUSE", "paused_user") {
		t.Fatal("pause still printing")
	}
	if PrintingFromState("FINISH", "printing") {
		t.Fatal("finish must win over leftover stage=printing")
	}
	if PrintingFromState("IDLE", "printing") {
		t.Fatal("idle")
	}
	if PrintingFromState("", "printing") {
		t.Fatal("leftover stage=printing without gcode must not keep boost on")
	}
	if !PrintingFromState("", "heatbed_preheating") {
		t.Fatal("live prep stage without gcode still counts")
	}
}

func TestPrintEndStartsBoostThenExpires(t *testing.T) {
	c := New()
	c.applyPrint(map[string]any{"gcode_state": "RUNNING", "mc_print_stage": float64(0)})
	if !c.PrintingOrBoost(30) {
		t.Fatal("should be on while running")
	}
	c.applyPrint(map[string]any{"gcode_state": "FINISH"})
	if !c.PrintingOrBoost(30) {
		t.Fatal("should stay on during boost window")
	}
	c.mu.Lock()
	c.printEnd = time.Now().Add(-31 * time.Minute)
	c.mu.Unlock()
	if c.PrintingOrBoost(30) {
		t.Fatal("should be off after 30 minutes")
	}
}

func TestFirstSnapshotFinishDoesNotInventBoost(t *testing.T) {
	c := New()
	c.applyPrint(map[string]any{"gcode_state": "FINISH"})
	if c.PrintingOrBoost(30) || c.FinishedWithin(20) {
		t.Fatal("cold start already finished: no boost, so auto can turn the switch off")
	}
	// 随后用户在打印机屏幕上点确认，FINISH -> IDLE，绝不能凭空捏造新的 print_ended_at
	c.applyPrint(map[string]any{"gcode_state": "IDLE"})
	if c.PrintingOrBoost(30) || c.FinishedWithin(20) {
		t.Fatal("ended-to-ended FINISH -> IDLE transition on cold boot must not invent printEnd")
	}
	if !c.HasPrintState() {
		t.Fatal("have snapshot")
	}
}

func TestFinishedWithinLifecycle(t *testing.T) {
	c := New()
	if c.FinishedWithin(20) {
		t.Fatal("cold boot empty client must not be FinishedWithin")
	}
	c.applyPrint(map[string]any{"gcode_state": "RUNNING"})
	if c.FinishedWithin(20) {
		t.Fatal("active print must return false for FinishedWithin")
	}
	c.applyPrint(map[string]any{"gcode_state": "FINISH"})
	if !c.FinishedWithin(20) {
		t.Fatal("just finished should be FinishedWithin(20)")
	}
	if c.FinishedWithin(0) || c.FinishedWithin(-5) {
		t.Fatal("non-positive minutes must return false")
	}
	// FINISH -> IDLE 仍保留原结束时刻
	c.applyPrint(map[string]any{"gcode_state": "IDLE"})
	if !c.FinishedWithin(20) {
		t.Fatal("IDLE after active finish should remain within window")
	}
	c.mu.Lock()
	c.printEnd = time.Now().Add(-21 * time.Minute)
	c.mu.Unlock()
	if c.FinishedWithin(20) {
		t.Fatal("expired window should return false")
	}
}

func TestClientIsPrintingAndLights(t *testing.T) {
	c := New()
	if c.IsPrinting() {
		t.Fatal("empty client should not be printing")
	}
	c.applyPrint(map[string]any{
		"gcode_state": "RUNNING",
		"lights_report": []any{
			map[string]any{"node": "chamber_light", "mode": "on"},
		},
	})
	if !c.IsPrinting() {
		t.Fatal("RUNNING should be printing")
	}
	if st := c.Status(); st["chamber_light"] != true {
		t.Fatalf("A1 lights_report chamber_light want true, got %v", st["chamber_light"])
	}
	c.applyPrint(map[string]any{
		"gcode_state": "PAUSE",
		"lights": []any{
			map[string]any{"node": "chamber_light", "on": false},
			map[string]any{"node": "work_light", "on": true},
		},
	})
	if !c.IsPrinting() {
		t.Fatal("PAUSE should be printing")
	}
	if st := c.Status(); st["chamber_light"] != false || st["work_light"] != true {
		t.Fatalf("X/P lights want false/true, got %v/%v", st["chamber_light"], st["work_light"])
	}
	c.applyPrint(map[string]any{"gcode_state": "FINISH"})
	if c.IsPrinting() {
		t.Fatal("FINISH should not be printing")
	}
	c.applyPrint(map[string]any{"gcode_state": "IDLE"})
	if c.IsPrinting() {
		t.Fatal("IDLE should not be printing")
	}
}

// startFakeTLSBroker 启动一个极简 TLS MQTT 3.1.1 服务端，校验纯局域网直连握手、用户名密码与并发重连无死锁。
func startFakeTLSBroker(t *testing.T) (addr string, connects *int32, lastUser, lastPass *atomic.Value, closeAll func()) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}

	var cnt int32
	var uVal, pVal atomic.Value
	var mu sync.Mutex
	conns := map[net.Conn]struct{}{}

	readMQTTPacket := func(r io.Reader) (byte, []byte, error) {
		var hdr [1]byte
		if _, err := io.ReadFull(r, hdr[:]); err != nil {
			return 0, nil, err
		}
		mul := 1
		rem := 0
		for {
			var b [1]byte
			if _, err := io.ReadFull(r, b[:]); err != nil {
				return 0, nil, err
			}
			rem += int(b[0]&127) * mul
			if b[0]&128 == 0 {
				break
			}
			mul *= 128
		}
		buf := make([]byte, rem)
		if rem > 0 {
			if _, err := io.ReadFull(r, buf); err != nil {
				return 0, nil, err
			}
		}
		return hdr[0], buf, nil
	}

	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			conns[conn] = struct{}{}
			mu.Unlock()
			go func(c net.Conn) {
				defer func() {
					mu.Lock()
					delete(conns, c)
					mu.Unlock()
					_ = c.Close()
				}()
				ptype, body, err := readMQTTPacket(c)
				if err != nil || (ptype>>4) != 1 {
					return
				}
				// Parse MQTT 3.1.1 CONNECT payload: protoName + level(1) + flags(1) + keepalive(2) + clientID + [user] + [pass]
				pos := 0
				readStr := func() string {
					if pos+2 > len(body) {
						return ""
					}
					n := int(binary.BigEndian.Uint16(body[pos : pos+2]))
					pos += 2
					if pos+n > len(body) {
						return ""
					}
					s := string(body[pos : pos+n])
					pos += n
					return s
				}
				_ = readStr() // "MQTT"
				if pos+4 <= len(body) {
					flags := body[pos+1]
					pos += 4
					_ = readStr() // clientID
					if flags&0x80 != 0 {
						uVal.Store(readStr())
					}
					if flags&0x40 != 0 {
						pVal.Store(readStr())
					}
				}
				atomic.AddInt32(&cnt, 1)
				// CONNACK (sessionPresent=0, rc=0)
				_, _ = c.Write([]byte{0x20, 0x02, 0x00, 0x00})
				for {
					pt, pl, err := readMQTTPacket(c)
					if err != nil {
						return
					}
					switch pt >> 4 {
					case 8: // SUBSCRIBE -> SUBACK
						if len(pl) >= 2 {
							_, _ = c.Write([]byte{0x90, 0x03, pl[0], pl[1], 0x00})
						}
					case 12: // PINGREQ -> PINGRESP
						_, _ = c.Write([]byte{0xD0, 0x00})
					case 14: // DISCONNECT
						return
					}
				}
			}(conn)
		}
	}()

	cleanup := func() {
		_ = ln.Close()
		mu.Lock()
		for c := range conns {
			_ = c.Close()
		}
		mu.Unlock()
	}
	return ln.Addr().String(), &cnt, &uVal, &pVal, cleanup
}

func TestPureLANReconnectAndDisconnectLockSafety(t *testing.T) {
	addr, cnt, uVal, pVal, stopBroker := startFakeTLSBroker(t)
	defer stopBroker()

	c := New()
	defer c.Close()
	// 纯局域网模式：没有云端 token，也没有云端账号密码
	c.Configure("cn", "", "", "03919A0001", "")
	c.ConfigureLAN(addr, "87654321", "03919A0001")
	c.Reconnect()

	st := c.Status()
	if st["configured"] != true || st["connected"] != true || st["lan"] != true {
		t.Fatalf("pure-LAN should be configured & connected without cloud token: %+v", st)
	}
	if atomic.LoadInt32(cnt) < 1 || uVal.Load() != "bblp" || pVal.Load() != "87654321" {
		t.Fatalf("expected LAN MQTT auth bblp/87654321, got cnt=%d user=%v pass=%v", atomic.LoadInt32(cnt), uVal.Load(), pVal.Load())
	}

	// 云端与局域网并存：即便云端登录失败（502），LAN 直连仍能照常连通
	cloudSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "cloud down", http.StatusBadGateway)
	}))
	defer cloudSrv.Close()
	oldBase := apiBaseOverride
	apiBaseOverride = cloudSrv.URL
	defer func() { apiBaseOverride = oldBase }()

	c.Configure("cn", "13800138000", "cloudpw", "03919A0001", "")
	c.ConfigureLAN(addr, "87654321", "03919A0001")
	c.Reconnect()
	if c.Status()["connected"] != true {
		t.Fatalf("LAN should still connect when cloud login fails: %+v", c.Status())
	}

	// 并发 Reconnect + 状态写入，验证 Disconnect(250) 不持锁、与 ConnectionLostHandler 不死锁
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Reconnect()
		}()
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.applyPrint(map[string]any{"gcode_state": "RUNNING", "mc_percent": float64(42)})
			_ = c.Status()
		}()
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("concurrent Reconnect + applyPrint deadlocked")
	}
}

func TestCloudAdapterListFilaments(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-tok" {
			t.Fatalf("auth header: %s", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"hits":[{"id":101,"filamentVendor":"Polymaker","filamentType":"PETG","filamentId":"PMPE06","color":"#FF5500"}]}`))
	}))
	defer srv.Close()
	oldBase := apiBaseOverride
	apiBaseOverride = srv.URL
	defer func() { apiBaseOverride = oldBase }()

	ad := NewCloudAdapter("cn", "test-tok")
	list, err := ad.ListFilaments()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].FilamentID != "PMPE06" || list[0].FilamentVendor != "Polymaker" {
		t.Fatalf("unexpected list: %+v", list)
	}
}

