package partner2048

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const DefaultURL = "https://mdaiapi.2346dv1m.work/api/v1/partner/short-drama/daily-report"

// Fetch validates a single closed Beijing day before any database writes.
func Fetch(endpoint, token, day string) ([]map[string]interface{}, error) {
	loc := time.FixedZone("Asia/Shanghai", 8*3600)
	date, err := time.ParseInLocation("2006-01-02", day, loc)
	now := time.Now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	if err != nil || !date.Before(today) {
		return nil, fmt.Errorf("2048: date must be YYYY-MM-DD before today")
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return nil, fmt.Errorf("2048: HTTPS endpoint required")
	}
	if strings.TrimSpace(token) == "" {
		return nil, fmt.Errorf("2048: report token missing")
	}
	q := u.Query()
	q.Set("startDate", day)
	q.Set("endDate", day)
	u.RawQuery = q.Encode()
	req, _ := http.NewRequest(http.MethodGet, u.String(), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	var resp *http.Response
	// The provider generates report caches asynchronously. Retry the same GET
	// after 10 seconds on 503, at most three retries (four total requests).
	for attempt := 0; attempt < 4; attempt++ {
		resp, err = client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("2048: upstream connection failed")
		}
		if resp.StatusCode != http.StatusServiceUnavailable || attempt == 3 {
			break
		}
		delay := 10 * time.Second
		if seconds, parseErr := strconv.Atoi(resp.Header.Get("Retry-After")); parseErr == nil && seconds > 10 && seconds <= 300 {
			delay = time.Duration(seconds) * time.Second
		}
		resp.Body.Close()
		log.Printf("2048 report preparing: date=%s HTTP=503 retry=%d/3 wait=%s", day, attempt+1, delay)
		time.Sleep(delay)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("2048: HTTP %d (retry-after=%s)", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	var result struct {
		Code int                      `json:"code"`
		Data []map[string]interface{} `json:"data"`
	}
	dec := json.NewDecoder(io.LimitReader(resp.Body, 32<<20))
	dec.UseNumber()
	if err := dec.Decode(&result); err != nil {
		return nil, fmt.Errorf("2048: invalid JSON response")
	}
	if result.Code != 200 {
		return nil, fmt.Errorf("2048: business code %d", result.Code)
	}
	for _, row := range result.Data {
		if _, err := Normalize(row, day); err != nil {
			return nil, err
		}
	}
	return result.Data, nil
}

var fields = map[string]string{
	"platform": "平台", "drama_id": "短剧ID", "drama_name": "短剧名称", "play_count": "播放次数", "uv": "独立用户", "follow_count": "追剧人数", "avg_watch_second": "平均观看秒数", "complete_rate": "完播率", "jump_rate": "跳出率", "d1_retention_rate": "D1留存率", "d7_retention_rate": "D7留存率", "recommend_convert_rate": "推荐转化率", "buy_count": "购买次数", "d1_comment_count": "D1评论数量", "d7_comment_count": "D7评论数量", "stat_date": "时间",
}

func Normalize(raw map[string]interface{}, day string) (map[string]interface{}, error) {
	row := make(map[string]interface{})
	for key, cn := range fields {
		v, ok := raw[key]
		if !ok {
			v = raw[cn]
		}
		row[key] = v
	}
	id := fmt.Sprint(row["drama_id"])
	if row["platform"] != "2048" || row["stat_date"] != day || id == "<nil>" || id == "" || len(id) > 50 {
		return nil, fmt.Errorf("2048: invalid platform, identity or date")
	}
	if _, err := strconv.ParseUint(id, 10, 64); err != nil {
		return nil, fmt.Errorf("2048: invalid drama ID")
	}
	row["drama_id"] = id
	for _, key := range []string{"play_count", "uv", "follow_count", "avg_watch_second", "complete_rate", "jump_rate", "d1_retention_rate", "d7_retention_rate", "recommend_convert_rate", "buy_count", "d1_comment_count", "d7_comment_count"} {
		if row[key] == nil {
			continue
		}
		value := strings.TrimSuffix(fmt.Sprint(row[key]), "%")
		n, err := strconv.ParseFloat(value, 64)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("2048: invalid metric %s", key)
		}
		row[key] = n
	}
	return row, nil
}
