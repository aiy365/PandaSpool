package bambu

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
)

type CloudFilament struct {
	ID             int64    `json:"id"`
	CreateType     string   `json:"createType"`
	FilamentVendor string   `json:"filamentVendor"`
	FilamentType   string   `json:"filamentType"`
	FilamentName   string   `json:"filamentName"`
	FilamentID     string   `json:"filamentId"`
	RFID           string   `json:"RFID"`
	Color          string   `json:"color"`
	ColorType      int      `json:"colorType"`
	Colors         []string `json:"colors"`
	NetWeight      int      `json:"netWeight"`
	TotalNetWeight int      `json:"totalNetWeight"`
	Note           string   `json:"note"`
	IsSupport      bool     `json:"isSupport"`
	TrayIDName     string   `json:"trayIdName"`
	Category       string   `json:"category"`
	InPrinter      bool     `json:"inPrinter"`
	Depleted       bool     `json:"depleted"`
}

type CloudAdapter struct {
	region string
	token  string
}

func NewCloudAdapter(region, token string) *CloudAdapter {
	return &CloudAdapter{
		region: region,
		token:  token,
	}
}

func (a *CloudAdapter) request(method, path string, body any) ([]byte, error) {
	url := apiBase(a.region) + path
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reqBody = bytes.NewReader(b)
	}

	req, err := http.NewRequest(method, url, reqBody)
	if err != nil {
		return nil, err
	}

	for k, v := range slicerHeaders() {
		req.Header.Set(k, v)
	}
	req.Header.Set("User-Agent", "BBL-Slicer/1.9.0")
	req.Header.Set("Authorization", "Bearer "+a.token)

	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	raw, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}

	if res.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", res.StatusCode, string(raw))
	}

	return raw, nil
}

func (a *CloudAdapter) ListFilaments() ([]CloudFilament, error) {
	raw, err := a.request(http.MethodGet, "/v1/design-user-service/my/filament/v2?limit=500", nil)
	if err != nil {
		return nil, err
	}

	var resp struct {
		Hits []CloudFilament `json:"hits"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, err
	}

	return resp.Hits, nil
}
