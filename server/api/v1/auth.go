package v1

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"alphahunter/middleware"
	"alphahunter/service"
)

// AuthHandler bundles the auth endpoints.
type AuthHandler struct {
	svc *service.AuthService
}

// NewAuthHandler 构造 AuthHandler。
func NewAuthHandler(svc *service.AuthService) *AuthHandler {
	return &AuthHandler{svc: svc}
}

// signupReq is the JSON body for POST /auth/signup.
type signupReq struct {
	Username string `json:"username" binding:"required"`
	Email    string `json:"email"`
	Password string `json:"password" binding:"required"`
}

type authResp struct {
	Token  string `json:"token"`
	UserID int64  `json:"user_id"`
}

// PostSignup POST /api/v1/auth/signup — create user + return JWT.
//
// Status codes:
//   201 — user created, returns {token, user_id}
//   400 — invalid username / weak password (ErrInvalidUsername / ErrWeakPassword)
//   409 — username or email already taken (ErrUserExists)
func (h *AuthHandler) PostSignup(c *gin.Context) {
	var req signupReq
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("signup:bad-json", service.ErrBadRequest))
		return
	}
	result, err := h.svc.Signup(c.Request.Context(), service.SignupRequest{
		Username: req.Username,
		Email:    req.Email,
		Password: req.Password,
	})
	if err != nil {
		writeServiceError(c, "Signup", err)
		return
	}
	c.JSON(http.StatusCreated, authResp{Token: result.Token, UserID: result.UserID})
}

// loginReq is the JSON body for POST /auth/login.
type loginReq struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

// PostLogin POST /api/v1/auth/login — verify password, return JWT.
//
// Status codes:
//   200 — returns {token, user_id}
//   401 — bad credentials (ErrInvalidCredentials) — generic message
//     to prevent user enumeration
//   403 — user inactive (ErrUserInactive)
func (h *AuthHandler) PostLogin(c *gin.Context) {
	var req loginReq
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("login:bad-json", service.ErrBadRequest))
		return
	}
	token, userID, err := h.svc.Login(c.Request.Context(), req.Username, req.Password)
	if err != nil {
		writeServiceError(c, "Login", err)
		return
	}
	c.JSON(http.StatusOK, authResp{Token: token, UserID: userID})
}

// GetMe GET /api/v1/auth/me — return current user info (auth required).
//
// Status codes:
//   200 — returns user
//   401 — invalid / missing token (handled by Auth middleware)
//   404 — user not found (ErrUserNotFound, e.g. user was deleted)
func (h *AuthHandler) GetMe(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("me:no-user-id", service.ErrUnauthorized))
		return
	}
	user, err := h.svc.GetUser(c.Request.Context(), uid)
	if err != nil {
		writeServiceError(c, "GetUser", err)
		return
	}
	c.JSON(http.StatusOK, user)
}
