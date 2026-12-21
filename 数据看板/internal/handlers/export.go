package handlers

import (
	"encoding/csv"
	"fmt"
	"html"
	"net/http"
	"strconv"
	"strings"
	"time"

	"drama-dashboard/internal/database"
	"drama-dashboard/internal/models"
	"github.com/gin-gonic/gin"
)

type exportField struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	SQL   string `json:"sql"`
}

var exportFields = []exportField{
	{"platform", "平台", "platform"}, {"drama_id", "短剧ID", "drama_id"}, {"drama_name", "短剧名称", "drama_name"},
	{"play_count", "播放次数", "play_count"}, {"d1_comment_count", "当日评论", "d1_comment_count"}, {"d7_comment_count", "7日评论", "d7_comment_count"},
	{"follow_count", "追剧人数", "follow_count"}, {"avg_watch_second", "平均观看秒数", "avg_watch_second"},
	{"complete_rate", "完播率", "complete_rate"}, {"jump_rate", "跳出率", "jump_rate"},
	{"d1_retention_rate", "D1留存率", "d1_retention_rate"}, {"d7_retention_rate", "D7留存率", "d7_retention_rate"},
	{"recommend_convert_rate", "推荐转化率", "recommend_convert_rate"}, {"buy_count", "购买数", "buy_count"},
	{"uv", "独立用户", "uv"}, {"stat_date", "统计日期", "stat_date"},
}

func exportFieldMap() map[string]exportField {
	result := make(map[string]exportField, len(exportFields))
	for _, f := range exportFields {
		result[f.Key] = f
	}
	return result
}

func ExportFields(c *gin.Context) { JSONRes(c, 200, "success", exportFields) }

func ExportDramaStats(c *gin.Context) {
	fields := exportFieldMap()
	requested := strings.Split(c.Query("fields"), ",")
	selected := make([]exportField, 0, len(requested))
	columns := make([]string, 0, len(requested))
	for _, key := range requested {
		if f, ok := fields[key]; ok {
			selected = append(selected, f)
			columns = append(columns, f.SQL)
		}
	}
	if len(selected) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"code": 400, "msg": "至少选择一个导出字段"})
		return
	}
	start, end := ValidateDateRange(c.Query("start_date"), c.Query("end_date"))
	query := authorizedData(c, database.DB.Table("drama_stats"))
	if start != "" {
		query = query.Where("stat_date >= ?", start)
	}
	if end != "" {
		query = query.Where("stat_date <= ?", end)
	}
	if p, ok := c.GetQuery("platforms"); ok {
		if p == "" {
			query = query.Where("1 = 0")
		} else {
			query = query.Where("platform IN ?", strings.Split(p, ","))
		}
	}
	if q := strings.TrimSpace(c.Query("q")); q != "" {
		query = query.Where("LOCATE(?, LOWER(drama_name)) > 0 OR LOCATE(?, LOWER(drama_id)) > 0", strings.ToLower(q), strings.ToLower(q))
	}
	if dramaID := strings.TrimSpace(c.Query("drama_id")); dramaID != "" {
		query = query.Where("drama_id = ?", dramaID)
	}
	if platform := strings.TrimSpace(c.Query("platform")); platform != "" {
		query = query.Where("platform = ?", platform)
	}
	var rows []map[string]interface{}
	if err := query.Select(strings.Join(columns, ", ")).Order("stat_date ASC, platform ASC, drama_id ASC").Find(&rows).Error; err != nil {
		c.JSON(500, gin.H{"code": 500, "msg": "导出数据失败"})
		return
	}
	format := strings.ToLower(c.DefaultQuery("format", "csv"))
	filename := "drama-stats-" + time.Now().Format("20060102-150405")
	if format == "xls" || format == "xlsx" {
		c.Header("Content-Type", "application/vnd.ms-excel; charset=utf-8")
		c.Header("Content-Disposition", `attachment; filename="`+filename+`.xls"`)
		c.Writer.WriteString("<html><meta charset=\"utf-8\"><table><tr>")
		for _, f := range selected {
			c.Writer.WriteString("<th>" + html.EscapeString(f.Label) + "</th>")
		}
		c.Writer.WriteString("</tr>")
		for _, row := range rows {
			c.Writer.WriteString("<tr>")
			for _, f := range selected {
				c.Writer.WriteString("<td>" + html.EscapeString(exportDisplayValue(f, row[f.SQL])) + "</td>")
			}
			c.Writer.WriteString("</tr>")
		}
		c.Writer.WriteString("</table></html>")
		return
	}
	c.Header("Content-Type", "text/csv; charset=utf-8")
	c.Header("Content-Disposition", `attachment; filename="`+filename+`.csv"`)
	c.Writer.Write([]byte{0xEF, 0xBB, 0xBF})
	writer := csv.NewWriter(c.Writer)
	header := make([]string, len(selected))
	for i, f := range selected {
		header[i] = f.Label
	}
	_ = writer.Write(header)
	for _, row := range rows {
		values := make([]string, len(selected))
		for i, f := range selected {
			values[i] = csvSafe(exportDisplayValue(f, row[f.SQL]))
		}
		_ = writer.Write(values)
	}
	writer.Flush()
}

func exportValue(value interface{}) string {
	if value == nil {
		return ""
	}
	if t, ok := value.(time.Time); ok {
		return t.Format("2006-01-02")
	}
	return fmt.Sprint(value)
}

func exportDisplayValue(field exportField, value interface{}) string {
	valueText := exportValue(value)
	if field.Key != "platform" || valueText == "" {
		return valueText
	}
	code := valueText
	if numeric, err := strconv.Atoi(code); err == nil {
		code = fmt.Sprintf("%03d", numeric)
	} else if len(code) < 3 {
		code = fmt.Sprintf("%03s", code)
	}
	return models.PlatformName(code)
}

func csvSafe(value string) string {
	if len(value) > 0 && strings.Contains("=+-@", value[:1]) {
		return "'" + value
	}
	return value
}

var _ = strconv.Itoa
