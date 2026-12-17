package handlers

import (
	"net/http/httptest"
	"strings"
	"testing"

	"drama-dashboard/internal/models"
	"github.com/gin-gonic/gin"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
)

func TestAuthorizedData(t *testing.T) {
	db, err := gorm.Open(mysql.New(mysql.Config{DSN: "root:test@tcp(localhost:3308)/test", SkipInitializeWithVersion: true}), &gorm.Config{DryRun: true, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name       string
		user       *models.User
		restricted bool
	}{
		{"anonymous", nil, true}, {"no grants", &models.User{Role: "user"}, true},
		{"restricted", &models.User{Role: "user", Platforms: []string{"028"}}, true},
		{"administrator", &models.User{Role: "admin"}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("GET", "/api/summary?platform=119&record_id=9&q=test", nil)
			if test.user != nil {
				c.Set("auth_user", test.user)
			}
			var rows []models.DramaStat
			query := analysisScope(c, db.Model(&models.DramaStat{})).Find(&rows)
			sql := query.Statement.SQL.String()
			if test.restricted && !strings.Contains(sql, "1 = 0") && !strings.Contains(sql, "platform IN") {
				t.Fatalf("missing authorization: %s", sql)
			}
			if test.user != nil && len(test.user.Platforms) > 0 && !strings.Contains(sql, "platform IN") {
				t.Fatal(sql)
			}
		})
	}
}

func TestAuthenticationGuards(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(MutationGuard())
	r.POST("/mutation", func(c *gin.Context) { c.Status(200) })
	r.GET("/private", RequireLogin(), func(c *gin.Context) { c.Status(200) })
	r.GET("/admin", RequireAdmin(), func(c *gin.Context) { c.Status(200) })
	for _, test := range []struct {
		method, path, header, origin string
		want                         int
	}{
		{"POST", "/mutation", "", "", 403}, {"POST", "/mutation", "Dashboard", "http://evil.example", 403},
		{"POST", "/mutation", "Dashboard", "http://example.com", 200}, {"GET", "/private", "", "", 401}, {"GET", "/admin", "", "", 403},
	} {
		req := httptest.NewRequest(test.method, "http://example.com"+test.path, nil)
		req.Header.Set("X-Requested-With", test.header)
		req.Header.Set("Origin", test.origin)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != test.want {
			t.Errorf("%s: got %d want %d", test.path, w.Code, test.want)
		}
	}
	if validPassword("short") || !validPassword("123456") || !validPassword("long-password-123") || validPassword(strings.Repeat("x", 73)) {
		t.Fatal("password length policy")
	}
}

func TestSuccessfulLoginClearsLimits(t *testing.T) {
	const key = "test:successful-login"
	clearLoginLimits(key)
	defer clearLoginLimits(key)
	for i := 0; i < 10; i++ {
		if !allowLogin(key) {
			t.Fatal("blocked before limit")
		}
	}
	if allowLogin(key) {
		t.Fatal("missing brute-force limit")
	}
	clearLoginLimits(key)
	for i := 0; i < 20; i++ {
		if !allowLogin(key) {
			t.Fatal("successful logins accumulated")
		}
		clearLoginLimits(key)
	}
}
