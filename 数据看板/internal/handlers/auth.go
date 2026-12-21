package handlers

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"drama-dashboard/internal/database"
	"drama-dashboard/internal/models"
	"github.com/gin-gonic/gin"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const sessionCookie = "dashboard_session"
const sessionLifetime = 12 * time.Hour

func authError(c *gin.Context, code int, message string) {
	c.AbortWithStatusJSON(code, Response{Code: code, Msg: message})
}

func validPassword(password string) bool { return len(password) >= 6 && len(password) <= 72 }

// Only creates the first administrator; restarting never resets an existing password.
func BootstrapAdmin() error {
	var count int64
	if err := database.DB.Model(&models.User{}).Where("username = ?", "admin").Count(&count).Error; err != nil {
		return err
	}
	if count != 0 {
		return nil
	}
	password := os.Getenv("ADMIN_INITIAL_PASSWORD")
	if !validPassword(password) {
		return fmt.Errorf("ADMIN_INITIAL_PASSWORD must contain 6-72 bytes for initial bootstrap")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	return database.DB.Create(&models.User{Username: "admin", PasswordHash: string(hash), Role: "admin", Enabled: true, MustChangePassword: true, Platforms: []string{}, Version: 1}).Error
}

func RecoverAdmin(password string) error {
	if !validPassword(password) {
		return errors.New("password must contain 6-72 bytes")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	var user models.User
	if err := database.DB.Where("username = ? AND role = ?", "admin", "admin").First(&user).Error; err != nil {
		return err
	}
	return mutateUser(user.ID, func(tx *gorm.DB, user *models.User) error {
		user.PasswordHash = string(hash)
		user.Enabled = true
		user.MustChangePassword = true
		return nil
	})
}

func AuthorizedHealthCount(c *gin.Context, count *int64) {
	authorizedData(c, database.DB.Table("drama_stats")).Count(count)
}

// A custom same-origin header plus Strict cookies protects every mutation, including login.
func MutationGuard() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024)
		if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead && c.Request.Method != http.MethodOptions {
			if c.GetHeader("X-Requested-With") != "Dashboard" {
				authError(c, 403, "请求来源校验失败")
				return
			}
			if origin := c.GetHeader("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || u.Host != c.Request.Host || (u.Scheme != "http" && u.Scheme != "https") {
					authError(c, 403, "不允许跨站请求")
					return
				}
			}
		}
		c.Next()
	}
}

func tokenHash(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func currentUser(c *gin.Context) *models.User {
	value, exists := c.Get("auth_user")
	if !exists {
		return nil
	}
	user, _ := value.(*models.User)
	return user
}

func RequireLogin() gin.HandlerFunc {
	return func(c *gin.Context) {
		token, err := c.Cookie(sessionCookie)
		if err != nil || len(token) != 64 {
			authError(c, 401, "请先登录")
			return
		}
		var session models.LoginSession
		if err := database.DB.Where("token_hash = ? AND expires_at > ?", tokenHash(token), time.Now()).First(&session).Error; err != nil {
			authError(c, 401, "登录已过期，请重新登录")
			return
		}
		var user models.User
		if err := database.DB.Where("id = ? AND enabled = ? AND deleted_at IS NULL", session.UserID, true).First(&user).Error; err != nil || user.Version != session.Version {
			authError(c, 401, "账号状态已变更，请重新登录")
			return
		}
		c.Set("auth_user", &user)
		if user.MustChangePassword && c.FullPath() != "/api/auth/me" && c.FullPath() != "/api/auth/password" && c.FullPath() != "/api/auth/logout" {
			authError(c, 403, "请先修改初始密码")
			return
		}
		c.Next()
	}
}

func RequireAdmin() gin.HandlerFunc {
	return func(c *gin.Context) {
		user := currentUser(c)
		if user == nil || user.Role != "admin" {
			authError(c, 403, "仅管理员可执行此操作")
			return
		}
		c.Next()
	}
}

// Every data query must use this scope; URL parameters can only narrow access.
func authorizedData(c *gin.Context, query *gorm.DB) *gorm.DB {
	user := currentUser(c)
	if user == nil {
		return query.Where("1 = 0")
	}
	if user.Role == "admin" {
		return query
	}
	if len(user.Platforms) == 0 {
		return query.Where("1 = 0")
	}
	return query.Where("platform IN ?", user.Platforms)
}

type loginBucket struct {
	Count int
	Until time.Time
}

var loginLimits = struct {
	sync.Mutex
	Entries map[string]loginBucket
}{Entries: make(map[string]loginBucket)}

func allowLogin(key string) bool {
	loginLimits.Lock()
	defer loginLimits.Unlock()
	now := time.Now()
	for key, bucket := range loginLimits.Entries {
		if now.After(bucket.Until) {
			delete(loginLimits.Entries, key)
		}
	}
	bucket := loginLimits.Entries[key]
	if bucket.Count >= 10 || (len(loginLimits.Entries) >= 10000 && bucket.Count == 0) {
		return false
	}
	if bucket.Count == 0 {
		bucket.Until = now.Add(15 * time.Minute)
	}
	bucket.Count++
	loginLimits.Entries[key] = bucket
	return true
}

func clearLoginLimits(keys ...string) {
	loginLimits.Lock()
	defer loginLimits.Unlock()
	for _, key := range keys {
		delete(loginLimits.Entries, key)
	}
}

func Login(c *gin.Context) {
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if c.ShouldBindJSON(&body) != nil || len(body.Username) > 64 || len(body.Password) > 72 {
		authError(c, 400, "账号或密码格式错误")
		return
	}
	body.Username = strings.ToLower(strings.TrimSpace(body.Username))
	// Trust only the connection address, not a client-controlled forwarding header.
	ip, _, _ := net.SplitHostPort(c.Request.RemoteAddr)
	if !allowLogin("user:"+body.Username) || !allowLogin("ip:"+ip) {
		authError(c, 429, "登录尝试过多，请15分钟后再试")
		return
	}
	var user models.User
	err := database.DB.Where("username = ? AND deleted_at IS NULL", body.Username).First(&user).Error
	if err != nil || !user.Enabled || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(body.Password)) != nil {
		authError(c, 401, "账号或密码错误，或账号已停用")
		return
	}
	clearLoginLimits("user:"+body.Username, "ip:"+ip)
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		authError(c, 500, "无法创建会话")
		return
	}
	token := hex.EncodeToString(bytes)
	session := models.LoginSession{TokenHash: tokenHash(token), UserID: user.ID, Version: user.Version, ExpiresAt: time.Now().Add(sessionLifetime)}
	if err := database.DB.Create(&session).Error; err != nil {
		authError(c, 500, "无法保存会话")
		return
	}
	database.DB.Where("expires_at < ?", time.Now()).Delete(&models.LoginSession{})
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(sessionCookie, token, int(sessionLifetime.Seconds()), "/", "", os.Getenv("COOKIE_SECURE") == "true", true)
	JSONRes(c, 200, "登录成功", user)
}

func Me(c *gin.Context) { JSONRes(c, 200, "success", currentUser(c)) }

func Logout(c *gin.Context) {
	if token, err := c.Cookie(sessionCookie); err == nil {
		database.DB.Where("token_hash = ?", tokenHash(token)).Delete(&models.LoginSession{})
	}
	c.SetSameSite(http.SameSiteStrictMode)
	c.SetCookie(sessionCookie, "", -1, "/", "", os.Getenv("COOKIE_SECURE") == "true", true)
	JSONRes(c, 200, "已退出登录", nil)
}

// Lock user rows so password changes, resets, and state changes cannot lose revocations.
func mutateUser(id uint, fn func(*gorm.DB, *models.User) error) error {
	return database.DB.Transaction(func(tx *gorm.DB) error {
		var user models.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND deleted_at IS NULL", id).First(&user).Error; err != nil {
			return err
		}
		if err := fn(tx, &user); err != nil {
			return err
		}
		user.Version++
		if err := tx.Save(&user).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", user.ID).Delete(&models.LoginSession{}).Error
	})
}

func ChangePassword(c *gin.Context) {
	var body struct {
		Old string `json:"old_password"`
		New string `json:"new_password"`
	}
	if c.ShouldBindJSON(&body) != nil || !validPassword(body.New) || len(body.Old) > 72 {
		authError(c, 400, "新密码需要6-72字节")
		return
	}
	err := mutateUser(currentUser(c).ID, func(tx *gorm.DB, user *models.User) error {
		if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(body.Old)) != nil {
			return errors.New("原密码不正确")
		}
		if body.New == body.Old {
			return errors.New("新密码不能与原密码相同")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(body.New), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		user.PasswordHash = string(hash)
		user.MustChangePassword = false
		return nil
	})
	if err != nil {
		authError(c, 400, "修改失败：请检查原密码及账号状态")
		return
	}
	Logout(c)
}

func PlatformCatalog(c *gin.Context) {
	var codes []string
	if err := database.DB.Model(&models.DramaStat{}).Distinct("platform").Order("platform").Pluck("platform", &codes).Error; err != nil {
		authError(c, 500, "读取平台失败")
		return
	}
	for _, code := range []string{"119", "131", "028", "116", "072", "073", "123", "101", "092", "046", "078"} {
		found := false
		for _, existing := range codes {
			if existing == code {
				found = true
			}
		}
		if !found {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	items := make([]gin.H, 0, len(codes))
	for _, code := range codes {
		items = append(items, gin.H{"code": code, "name": models.PlatformName(code)})
	}
	JSONRes(c, 200, "success", items)
}

func ListUsers(c *gin.Context) {
	users := []models.User{}
	if err := database.DB.Where("deleted_at IS NULL").Order("id").Find(&users).Error; err != nil {
		authError(c, 500, "读取用户失败")
		return
	}
	JSONRes(c, 200, "success", users)
}

type userInput struct {
	Username  string   `json:"username"`
	Password  string   `json:"password"`
	Enabled   *bool    `json:"enabled"`
	Platforms []string `json:"platforms"`
}

func validatePlatforms(codes []string) ([]string, error) {
	if len(codes) > 200 {
		return nil, errors.New("授权平台过多")
	}
	var known []string
	if err := database.DB.Model(&models.DramaStat{}).Distinct("platform").Pluck("platform", &known).Error; err != nil {
		return nil, err
	}
	valid := map[string]bool{}
	for _, code := range append(known, "119", "131", "028", "116", "072", "073", "123", "101", "092", "046", "078") {
		valid[code] = true
	}
	result := []string{}
	seen := map[string]bool{}
	for _, code := range codes {
		if !valid[code] {
			return nil, fmt.Errorf("未知平台：%s", code)
		}
		if !seen[code] {
			result = append(result, code)
			seen[code] = true
		}
	}
	sort.Strings(result)
	return result, nil
}

func CreateUser(c *gin.Context) {
	var body userInput
	if c.ShouldBindJSON(&body) != nil {
		authError(c, 400, "参数错误")
		return
	}
	body.Username = strings.ToLower(strings.TrimSpace(body.Username))
	if !regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]{2,63}$`).MatchString(body.Username) || !validPassword(body.Password) {
		authError(c, 400, "账号需3-64位字母数字或_.-，密码需6-72字节")
		return
	}
	platforms, err := validatePlatforms(body.Platforms)
	if err != nil || len(platforms) == 0 {
		authError(c, 400, "请至少选择一个有效平台")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		authError(c, 500, "密码处理失败")
		return
	}
	user := models.User{Username: body.Username, PasswordHash: string(hash), Role: "user", Enabled: true, Platforms: platforms, MustChangePassword: true, Version: 1}
	if err := database.DB.Create(&user).Error; err != nil {
		authError(c, 409, "创建失败，账号可能已存在（删除后的账号名不重复使用）")
		return
	}
	JSONRes(c, 200, "账号已创建，首次登录需修改密码", user)
}

func UpdateUser(c *gin.Context) {
	var body userInput
	if c.ShouldBindJSON(&body) != nil || body.Enabled == nil {
		authError(c, 400, "参数错误")
		return
	}
	platforms, err := validatePlatforms(body.Platforms)
	if err != nil {
		authError(c, 400, "授权平台无效")
		return
	}
	id := parseUserID(c)
	err = mutateUser(id, func(tx *gorm.DB, user *models.User) error {
		if user.Role == "admin" {
			return errors.New("初始管理员不可停用或修改授权")
		}
		user.Enabled = *body.Enabled
		user.Platforms = platforms
		return nil
	})
	if err != nil {
		authError(c, 400, "更新失败，管理员不可停用或修改授权")
		return
	}
	JSONRes(c, 200, "账号及平台授权已更新，旧会话已失效", nil)
}

func parseUserID(c *gin.Context) uint { var id uint; fmt.Sscanf(c.Param("id"), "%d", &id); return id }

func DeleteUser(c *gin.Context) {
	err := mutateUser(parseUserID(c), func(tx *gorm.DB, user *models.User) error {
		if user.Role == "admin" {
			return errors.New("管理员不可删除")
		}
		now := time.Now()
		user.DeletedAt = &now
		user.Enabled = false
		return nil
	})
	if err != nil {
		authError(c, 400, "删除失败，管理员不可删除")
		return
	}
	JSONRes(c, 200, "账号已删除，业务数据不受影响", nil)
}

func ResetPassword(c *gin.Context) {
	var body struct {
		Password string `json:"password"`
	}
	if c.ShouldBindJSON(&body) != nil || !validPassword(body.Password) {
		authError(c, 400, "密码需6-72字节")
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(body.Password), bcrypt.DefaultCost)
	if err != nil {
		authError(c, 500, "密码处理失败")
		return
	}
	err = mutateUser(parseUserID(c), func(tx *gorm.DB, user *models.User) error {
		if user.Role == "admin" {
			return errors.New("管理员请使用本人修改密码功能")
		}
		user.PasswordHash = string(hash)
		user.MustChangePassword = true
		return nil
	})
	if err != nil {
		authError(c, 400, "重置失败，管理员请使用本人修改密码功能")
		return
	}
	JSONRes(c, 200, "密码已重置，旧会话已失效，下次登录需改密", nil)
}
