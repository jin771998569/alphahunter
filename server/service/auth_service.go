package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/model"
)

var (
	// ErrUserExists 用户名已被注册。
	ErrUserExists = Wrap("auth:user-exists", ErrConflict)
	// ErrInvalidCredentials 用户名/密码不匹配。
	ErrInvalidCredentials = Wrap("auth:bad-credentials", ErrUnauthorized)
	// ErrUserNotFound 用户不存在（区分于 bad-credentials 防 enumeration）。
	ErrUserNotFound = Wrap("auth:user-not-found", ErrUnauthorized)
	// ErrUserInactive 用户被禁用。
	ErrUserInactive = Wrap("auth:user-inactive", ErrForbidden)
	// ErrWeakPassword 密码强度不足。
	ErrWeakPassword = Wrap("auth:weak-password", ErrBadRequest)
	// ErrInvalidUsername 用户名格式不合法。
	ErrInvalidUsername = Wrap("auth:invalid-username", ErrBadRequest)
	// ErrInvalidToken JWT 签发 / 校验失败。
	ErrInvalidToken = Wrap("auth:invalid-token", ErrUnauthorized)
)

const (
	// minPasswordLen bcrypt hash 的最小密码长度。
	// 太短的密码即使 hash 也容易被暴力破解。
	minPasswordLen = 8
	// maxUsernameLen 用户名最大长度（与 model.User.Username size 匹配）。
	maxUsernameLen = 32
)

// AuthService 负责用户注册 / 登录 / JWT 签发 / 校验。
//
// 密码 hash 用 bcrypt（cost = bcrypt.DefaultCost = 10）。
// JWT 用 HMAC-SHA256（HS256），payload 含 user_id / exp / iat。
type AuthService struct {
	db  *gorm.DB
	cfg config.JWT
}

// NewAuthService 构造 AuthService。
func NewAuthService(db *gorm.DB, cfg config.JWT) *AuthService {
	return &AuthService{db: db, cfg: cfg}
}

// SignupRequest 注册请求。
type SignupRequest struct {
	Username string
	Email    string
	Password string
}

// SignupResult 注册成功返回 user_id + JWT。
type SignupResult struct {
	UserID int64
	Token  string
}

// Signup 注册新用户：参数校验 + 唯一性检查 + bcrypt 密码 hash + 创建 user + 签发 JWT。
func (s *AuthService) Signup(ctx context.Context, req SignupRequest) (*SignupResult, error) {
	req.Username = strings.TrimSpace(req.Username)
	if !isValidUsername(req.Username) {
		return nil, ErrInvalidUsername
	}
	if len(req.Password) < minPasswordLen {
		return nil, ErrWeakPassword
	}

	// bcrypt 密码 hash（cost = DefaultCost = 10）
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, Wrap(fmt.Sprintf("Signup:bcrypt:%v", err), ErrInternal)
	}

	user := &model.User{
		Username:     req.Username,
		PasswordHash: string(hash),
		IsActive:     1,
	}
	if req.Email != "" {
		email := strings.TrimSpace(req.Email)
		user.Email = &email
	}

	// Create：username / email 唯一索引冲突时返回 ErrUserExists
	if err := s.db.WithContext(ctx).Create(user).Error; err != nil {
		if isUniqueViolation(err) {
			return nil, ErrUserExists
		}
		return nil, Wrap(fmt.Sprintf("Signup:create:%v", err), ErrInternal)
	}

	token, err := s.issueToken(user.ID)
	if err != nil {
		return nil, err
	}
	return &SignupResult{UserID: user.ID, Token: token}, nil
}

// Login 登录：用户名 + 密码验证，返回 JWT + user_id。
func (s *AuthService) Login(ctx context.Context, username, password string) (string, int64, error) {
	username = strings.TrimSpace(username)
	if username == "" || password == "" {
		return "", 0, ErrInvalidCredentials
	}

	var user model.User
	if err := s.db.WithContext(ctx).Where("username = ?", username).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return "", 0, ErrInvalidCredentials
		}
		return "", 0, Wrap(fmt.Sprintf("Login:find:%v", err), ErrInternal)
	}
	if user.IsActive == 0 {
		return "", 0, ErrUserInactive
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)); err != nil {
		return "", 0, ErrInvalidCredentials
	}

	token, err := s.issueToken(user.ID)
	if err != nil {
		return "", 0, err
	}
	return token, user.ID, nil
}

// VerifyToken 校验 JWT，返回 user_id。
//
// 失败统一返回 ErrInvalidToken（不区分 expired / malformed / signature，
// 减少信息泄露）。
func (s *AuthService) VerifyToken(tokenStr string) (int64, error) {
	if tokenStr == "" {
		return 0, ErrInvalidToken
	}
	token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(s.cfg.SigningKey), nil
	})
	if err != nil || !token.Valid {
		return 0, ErrInvalidToken
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return 0, ErrInvalidToken
	}
	// user_id 必须是 number
	uid, ok := claims["user_id"].(float64)
	if !ok {
		return 0, ErrInvalidToken
	}
	return int64(uid), nil
}

// GetUser 取 user 信息（用于 /auth/me 端点）。
func (s *AuthService) GetUser(ctx context.Context, userID int64) (*model.User, error) {
	var user model.User
	if err := s.db.WithContext(ctx).First(&user, userID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrUserNotFound
		}
		return nil, Wrap(fmt.Sprintf("GetUser:%v", err), ErrInternal)
	}
	return &user, nil
}

// issueToken 签发 HS256 JWT，payload {user_id, exp, iat}。
func (s *AuthService) issueToken(userID int64) (string, error) {
	now := time.Now()
	expSec := s.cfg.ExpiresTime
	if expSec <= 0 {
		expSec = 7200 // default 2h
	}
	claims := jwt.MapClaims{
		"user_id": userID,
		"iat":     now.Unix(),
		"exp":     now.Add(time.Duration(expSec) * time.Second).Unix(),
	}
	if s.cfg.Issuer != "" {
		claims["iss"] = s.cfg.Issuer
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(s.cfg.SigningKey))
}

// isValidUsername 用户名只允许字母 / 数字 / 下划线，长度 3-32。
func isValidUsername(s string) bool {
	if len(s) < 3 || len(s) > maxUsernameLen {
		return false
	}
	for _, r := range s {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_') {
			return false
		}
	}
	return true
}
