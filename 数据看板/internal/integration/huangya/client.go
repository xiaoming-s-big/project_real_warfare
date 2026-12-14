package huangya

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// API 响应结构体
type DramaStatResponse struct {
	Code int         `json:"code"`
	Msg  string      `json:"msg"`
	Data []StatItem  `json:"data"`
}

type StatItem struct {
	Platform             string      `json:"platform"`
	DramaID              interface{} `json:"drama_id"` // 兼容数字或字符串格式
	DramaName            string      `json:"drama_name"`
	PlayCount            int         `json:"play_count"`
	UV                   int         `json:"uv"`
	FollowCount          int         `json:"follow_count"`
	AvgWatchSecond       float64     `json:"avg_watch_second"`
	CompleteRate         interface{} `json:"complete_rate"`
	JumpRate             interface{} `json:"jump_rate"`
	D1RetentionRate      interface{} `json:"d1_retention_rate"`
	D7RetentionRate      interface{} `json:"d7_retention_rate"`
	RecommendConvertRate interface{} `json:"recommend_convert_rate"`
	BuyCount             interface{} `json:"buy_count"` // 兼容数字或字符串格式
	D1CommentCount       int         `json:"d1_comment_count"`
	D7CommentCount       int     `json:"d7_comment_count"`
	StatDate             string  `json:"stat_date"`
}

type Client struct {
	BaseURL string
	HTTP    *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: baseURL,
		HTTP: &http.Client{
			Timeout: 30 * time.Second,
		},
	}
}

// FetchDramaStats 调用接口拉取指定日期的数据
func (c *Client) FetchDramaStats(statDate string) ([]StatItem, error) {
	// 修正为文档要求的 findDramaStatAll 路径
	url := fmt.Sprintf("%s/web/dataReport/findDramaStatAll", c.BaseURL)
	
	payload := map[string]string{
		"stat_date": statDate,
	}
	body, _ := json.Marshal(payload)
	
	req, err := http.NewRequest("POST", url, bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API error: status code %d", resp.StatusCode)
	}
	
	var res DramaStatResponse
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	
	if res.Code != 200 {
		return nil, fmt.Errorf("API business error: %s", res.Msg)
	}
	
	return res.Data, nil
}
