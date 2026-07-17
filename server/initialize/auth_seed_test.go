package initialize

import (
	"testing"

	"golang.org/x/crypto/bcrypt"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/model"
	"alphahunter/service"
)

func newSeedTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.User{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestSeedDefaultAdmin_EmptyDB_CreatesUser(t *testing.T) {
	db := newSeedTestDB(t)
	svc := service.NewAuthService(db, config.JWT{
		SigningKey: "x", ExpiresTime: 86400, Issuer: "test",
	})
	cfg := config.Auth{
		SeedDefaultAdmin: true,
		SeedUsername:     "admin",
		SeedPassword:     "admin123",
	}
	seedDefaultAdmin(svc, db, cfg)

	var u model.User
	if err := db.Where("username = ?", "admin").First(&u).Error; err != nil {
		t.Fatalf("admin user not found: %v", err)
	}
	if u.IsActive != 1 {
		t.Errorf("IsActive = %d, want 1", u.IsActive)
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte("admin123")); err != nil {
		t.Errorf("password hash doesn't match admin123: %v", err)
	}
}

func TestSeedDefaultAdmin_PopulatedDB_NoOp(t *testing.T) {
	db := newSeedTestDB(t)
	svc := service.NewAuthService(db, config.JWT{SigningKey: "x", ExpiresTime: 86400, Issuer: "test"})
	db.Create(&model.User{Username: "alice", PasswordHash: "x", IsActive: 1})

	cfg := config.Auth{
		SeedDefaultAdmin: true,
		SeedUsername:     "admin",
		SeedPassword:     "admin123",
	}
	seedDefaultAdmin(svc, db, cfg)

	var count int64
	db.Model(&model.User{}).Where("username = ?", "admin").Count(&count)
	if count != 0 {
		t.Errorf("admin was seeded despite existing user, count=%d", count)
	}
	db.Model(&model.User{}).Where("username = ?", "alice").Count(&count)
	if count != 1 {
		t.Errorf("alice missing, count=%d", count)
	}
}

func TestSeedDefaultAdmin_Disabled_NoOp(t *testing.T) {
	db := newSeedTestDB(t)
	svc := service.NewAuthService(db, config.JWT{SigningKey: "x", ExpiresTime: 86400, Issuer: "test"})
	cfg := config.Auth{
		SeedDefaultAdmin: false,
		SeedUsername:     "admin",
		SeedPassword:     "admin123",
	}
	seedDefaultAdmin(svc, db, cfg)

	var count int64
	db.Model(&model.User{}).Count(&count)
	if count != 0 {
		t.Errorf("seed happened despite seed_default_admin=false, count=%d", count)
	}
}

func TestSeedDefaultAdmin_EmptyCredentials_NoOp(t *testing.T) {
	db := newSeedTestDB(t)
	svc := service.NewAuthService(db, config.JWT{SigningKey: "x", ExpiresTime: 86400, Issuer: "test"})
	cfg := config.Auth{
		SeedDefaultAdmin: true,
		SeedUsername:     "admin",
		SeedPassword:     "",
	}
	seedDefaultAdmin(svc, db, cfg)

	var count int64
	db.Model(&model.User{}).Count(&count)
	if count != 0 {
		t.Errorf("seed happened with empty password, count=%d", count)
	}
}
