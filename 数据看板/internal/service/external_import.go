package service

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"drama-dashboard/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var externalZone = time.FixedZone("Asia/Shanghai", 8*60*60)

func externalTime(value string) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	for _, layout := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999Z07:00", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, value, externalZone); err == nil {
			t = t.UTC()
			return &t, nil
		}
	}
	return nil, fmt.Errorf("时间格式无效: %s", value)
}

// Strict UTF-8 CSV reader handles BOM, quoted commas and multiline comments.
func readExternalCSV(path string, required []string, visit func(map[string]string) error) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	r := csv.NewReader(f)
	headers, err := r.Read()
	if err != nil {
		return err
	}
	headers[0] = strings.TrimPrefix(headers[0], "\ufeff")
	seen := map[string]bool{}
	for _, header := range headers {
		if seen[header] {
			return fmt.Errorf("重复表头: %s", header)
		}
		seen[header] = true
	}
	for _, key := range required {
		if !seen[key] {
			return fmt.Errorf("缺少表头: %s", key)
		}
	}
	for line := 2; ; line++ {
		values, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fmt.Errorf("CSV 第 %d 条: %w", line, err)
		}
		row := make(map[string]string, len(headers))
		for i, value := range values {
			if !utf8.ValidString(value) {
				return fmt.Errorf("CSV 第 %d 条不是 UTF-8", line)
			}
			row[headers[i]] = value
		}
		if err := visit(row); err != nil {
			return fmt.Errorf("CSV 第 %d 条: %w", line, err)
		}
	}
	return nil
}

func externalID(value string) error {
	if value == "" || utf8.RuneCountInString(value) > 64 || strings.TrimSpace(value) != value {
		return fmt.Errorf("ID 为空、过长或含首尾空格")
	}
	return nil
}

// ImportExternal replaces one source/cutoff atomically. Reimport never inflates counts.
// Only explicit business fields are retained; crawler diagnostics are ignored.
func ImportExternal(db *gorm.DB, source, masterPath, commentsPath string) (*models.ExternalBatch, error) {
	if source == "" || utf8.RuneCountInString(source) > 64 {
		return nil, fmt.Errorf("source 必须为 1-64 个字符")
	}
	dramas := []models.ExternalDrama{}
	var cutoff *time.Time
	ids := map[string]bool{}
	masterHeaders := []string{"视频ID", "剧名", "标签", "评分", "总播放量", "总评论数", "上线时间", "集数", "最新评论时间", "24h新增评论", "3天内新增评论", "7天内新增评论", "热度heat", "统计截止时间"}
	err := readExternalCSV(masterPath, masterHeaders, func(row map[string]string) error {
		id := row["视频ID"]
		if err := externalID(id); err != nil {
			return err
		}
		if ids[id] {
			return fmt.Errorf("重复视频ID: %s", id)
		}
		ids[id] = true
		stamp, err := externalTime(row["统计截止时间"])
		if err != nil {
			return err
		}
		if stamp == nil {
			return fmt.Errorf("统计截止时间不能为空")
		}
		if cutoff != nil && !cutoff.Equal(*stamp) {
			return fmt.Errorf("主表必须为同一统计截止时间")
		}
		cutoff = stamp
		d := models.ExternalDrama{VideoID: id, Name: row["剧名"], Tags: row["标签"]}
		if row["评分"] != "" {
			rating, err := strconv.ParseFloat(row["评分"], 64)
			if err != nil || math.IsNaN(rating) || math.IsInf(rating, 0) || rating < 0 {
				return fmt.Errorf("评分无效")
			}
			d.Rating = &rating
		}
		if d.ReleasedAt, err = externalTime(row["上线时间"]); err != nil {
			return err
		}
		if d.LatestCommentAt, err = externalTime(row["最新评论时间"]); err != nil {
			return err
		}
		for key, target := range map[string]*int64{"总播放量": &d.TotalPlays, "总评论数": &d.TotalComments, "集数": &d.Episodes, "24h新增评论": &d.Comments24h, "3天内新增评论": &d.Comments3d, "7天内新增评论": &d.Comments7d, "热度heat": &d.Heat} {
			value, err := strconv.ParseInt(row[key], 10, 64)
			if err != nil || value < 0 {
				return fmt.Errorf("%s 必须是非负整数", key)
			}
			*target = value
		}
		dramas = append(dramas, d)
		return nil
	})
	if err != nil {
		return nil, err
	}
	if cutoff == nil {
		return nil, fmt.Errorf("主表没有数据")
	}
	batch := models.ExternalBatch{Source: source, Cutoff: *cutoff, DramaCount: len(dramas)}
	err = db.Session(&gorm.Session{Logger: db.Logger.LogMode(logger.Silent)}).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoUpdates: clause.AssignmentColumns([]string{"drama_count"})}).Create(&batch).Error; err != nil {
			return err
		}
		if err := tx.Where("source = ? AND cutoff = ?", source, *cutoff).First(&batch).Error; err != nil {
			return err
		}
		if err := tx.Where("batch_id = ?", batch.ID).Delete(&models.ExternalComment{}).Error; err != nil {
			return err
		}
		if err := tx.Where("batch_id = ?", batch.ID).Delete(&models.ExternalDrama{}).Error; err != nil {
			return err
		}
		for i := range dramas {
			dramas[i].BatchID = batch.ID
		}
		if err := tx.CreateInBatches(dramas, 250).Error; err != nil {
			return err
		}
		comments := make([]models.ExternalComment, 0, 500)
		flush := func() error {
			if len(comments) == 0 {
				return nil
			}
			err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(&comments).Error
			comments = comments[:0]
			return err
		}
		err := readExternalCSV(commentsPath, []string{"视频ID", "剧名", "评论人", "内容", "评论时间", "地区", "评论ID", "点赞数", "回复数", "用户ID"}, func(row map[string]string) error {
			for _, key := range []string{"视频ID", "评论ID"} {
				if err := externalID(row[key]); err != nil {
					return err
				}
			}
			if row["用户ID"] != "" {
				if err := externalID(row["用户ID"]); err != nil {
					return err
				}
			}
			if !ids[row["视频ID"]] {
				return fmt.Errorf("评论视频不在主表中: %s", row["视频ID"])
			}
			stamp, err := externalTime(row["评论时间"])
			if err != nil {
				return err
			}
			if stamp == nil {
				return fmt.Errorf("评论时间不能为空")
			}
			c := models.ExternalComment{BatchID: batch.ID, CommentID: row["评论ID"], VideoID: row["视频ID"], DramaName: row["剧名"], Author: row["评论人"], Content: row["内容"], CommentedAt: *stamp, Region: row["地区"], UserID: row["用户ID"]}
			for key, target := range map[string]*int64{"点赞数": &c.Likes, "回复数": &c.Replies} {
				value, err := strconv.ParseInt(row[key], 10, 64)
				if err != nil || value < 0 {
					return fmt.Errorf("%s 无效", key)
				}
				*target = value
			}
			comments = append(comments, c)
			if len(comments) >= 500 {
				return flush()
			}
			return nil
		})
		if err != nil {
			return err
		}
		if err := flush(); err != nil {
			return err
		}
		var count int64
		if err := tx.Model(&models.ExternalComment{}).Where("batch_id = ?", batch.ID).Count(&count).Error; err != nil {
			return err
		}
		batch.CommentCount = int(count)
		return tx.Model(&batch).Updates(map[string]interface{}{"comment_count": count, "drama_count": len(dramas)}).Error
	})
	return &batch, err
}
