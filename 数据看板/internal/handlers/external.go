package handlers

import (
	"strconv"
	"strings"
	"time"

	"drama-dashboard/internal/database"
	"drama-dashboard/internal/models"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

func ExternalBatches(c *gin.Context) {
	items := []models.ExternalBatch{}
	if err := database.DB.Order("cutoff DESC, id DESC").Limit(200).Find(&items).Error; err != nil {
		authError(c, 500, "读取采集批次失败")
		return
	}
	JSONRes(c, 200, "success", items)
}

func externalBatch(c *gin.Context) (models.ExternalBatch, bool) {
	var batch models.ExternalBatch
	id, err := strconv.ParseUint(c.Query("batch_id"), 10, 32)
	if err != nil || id == 0 {
		authError(c, 400, "请选择有效批次")
		return batch, false
	}
	if err := database.DB.First(&batch, id).Error; err != nil {
		authError(c, 404, "批次不存在")
		return batch, false
	}
	return batch, true
}

func externalPage(c *gin.Context) (int, int) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	if page < 1 {
		page = 1
	}
	if page > 1000000 {
		page = 1000000
	}
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if size < 1 || size > 100 {
		size = 20
	}
	return page, size
}

func externalSearch(c *gin.Context, q *gorm.DB) *gorm.DB {
	if term := strings.TrimSpace(c.Query("q")); term != "" {
		q = q.Where("LOCATE(?, name) > 0 OR LOCATE(?, video_id) > 0 OR LOCATE(?, tags) > 0", term, term, term)
	}
	return q
}

func ExternalDramas(c *gin.Context) {
	batch, ok := externalBatch(c)
	if !ok {
		return
	}
	query := func() *gorm.DB {
		return externalSearch(c, database.DB.Model(&models.ExternalDrama{}).Where("batch_id = ?", batch.ID))
	}
	var summary struct {
		Dramas        int64 `json:"dramas"`
		TotalPlays    int64 `json:"total_plays"`
		TotalComments int64 `json:"total_comments"`
		Comments24h   int64 `json:"comments_24h"`
		Comments3d    int64 `json:"comments_3d"`
		Comments7d    int64 `json:"comments_7d"`
	}
	if err := query().Select("COUNT(*) AS dramas, COALESCE(SUM(total_plays),0) AS total_plays, COALESCE(SUM(total_comments),0) AS total_comments, COALESCE(SUM(comments24h),0) AS comments24h, COALESCE(SUM(comments3d),0) AS comments3d, COALESCE(SUM(comments7d),0) AS comments7d").Scan(&summary).Error; err != nil {
		authError(c, 500, "读取外部汇总失败")
		return
	}
	sorts := map[string]string{"video_id": "video_id", "name": "name", "tags": "tags", "rating": "rating", "total_plays": "total_plays", "total_comments": "total_comments", "comments_24h": "comments24h", "comments_3d": "comments3d", "comments_7d": "comments7d", "heat": "heat", "episodes": "episodes", "released_at": "released_at", "latest_comment_at": "latest_comment_at"}
	sort := sorts[c.DefaultQuery("sort", "comments_24h")]
	if sort == "" {
		authError(c, 400, "排序字段无效")
		return
	}
	direction := strings.ToLower(c.DefaultQuery("direction", "desc"))
	if direction != "asc" && direction != "desc" {
		authError(c, 400, "排序方向无效")
		return
	}
	page, size := externalPage(c)
	items := []models.ExternalDrama{}
	if err := query().Order(sort + " " + direction + ", video_id ASC").Offset((page - 1) * size).Limit(size).Find(&items).Error; err != nil {
		authError(c, 500, "读取外部剧目失败")
		return
	}
	JSONRes(c, 200, "success", gin.H{"batch": batch, "summary": summary, "items": items, "total": summary.Dramas, "page": page, "page_size": size})
}

func ExternalComments(c *gin.Context) {
	batch, ok := externalBatch(c)
	if !ok {
		return
	}
	video := c.Query("video_id")
	if video == "" {
		authError(c, 400, "请选择剧目")
		return
	}
	query := func() *gorm.DB {
		return database.DB.Model(&models.ExternalComment{}).Where("batch_id = ? AND video_id = ?", batch.ID, video)
	}
	var total int64
	if err := query().Count(&total).Error; err != nil {
		authError(c, 500, "读取评论数量失败")
		return
	}
	page, size := externalPage(c)
	items := []models.ExternalComment{}
	if err := query().Order("commented_at DESC, comment_id DESC").Offset((page - 1) * size).Limit(size).Find(&items).Error; err != nil {
		authError(c, 500, "读取评论失败")
		return
	}
	type daily struct {
		Day   string `json:"day"`
		Count int64  `json:"count"`
	}
	days := []daily{}
	// CSV wall-clock times and the application DSN use Beijing time.
	start := batch.Cutoff.Add(-30 * 24 * time.Hour)
	if err := query().Where("commented_at >= ? AND commented_at <= ?", start, batch.Cutoff).Select("DATE_FORMAT(commented_at, '%Y-%m-%d') AS day, COUNT(*) AS count").Group("day").Order("day").Scan(&days).Error; err != nil {
		authError(c, 500, "读取评论分布失败")
		return
	}
	JSONRes(c, 200, "success", gin.H{"items": items, "total": total, "page": page, "page_size": size, "daily": days})
}
