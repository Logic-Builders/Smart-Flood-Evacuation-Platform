package handlers

import (
	"crypto/subtle"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/logicbuilders/flood-evacuation-backend/config"
	"github.com/logicbuilders/flood-evacuation-backend/internal/interfaces/dto"
	jwtutil "github.com/logicbuilders/flood-evacuation-backend/pkg/jwt"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	adminUsername     string
	adminPasswordHash []byte
	adminID           string
}

// NewAuthHandler hashes the configured admin password once at startup. It
// fails (rather than silently locking everyone out) if hashing is impossible,
// for example for a password longer than bcrypt's 72-byte limit.
func NewAuthHandler(cfg *config.Config) (*AuthHandler, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(cfg.AdminPassword), bcrypt.DefaultCost)
	if err != nil {
		return nil, fmt.Errorf("ADMIN_PASSWORD cannot be used (bcrypt allows at most 72 bytes): %w", err)
	}
	return &AuthHandler{
		adminUsername:     cfg.AdminUsername,
		adminPasswordHash: hash,
		adminID:           "admin-001",
	}, nil
}

func (h *AuthHandler) Login(c *gin.Context) {
	var req dto.LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		respondError(c, http.StatusBadRequest, "username and password required")
		return
	}

	// Always run the password comparison, and give the same answer for a wrong
	// username and a wrong password, so neither the message nor the response
	// time reveals whether the username exists.
	userOK := subtle.ConstantTimeCompare([]byte(req.Username), []byte(h.adminUsername)) == 1
	passOK := bcrypt.CompareHashAndPassword(h.adminPasswordHash, []byte(req.Password)) == nil
	if !userOK || !passOK {
		respondError(c, http.StatusUnauthorized, "invalid credentials")
		return
	}

	token, err := jwtutil.GenerateToken(h.adminID, "ADMIN")
	if err != nil {
		respondInternal(c, "could not generate token", err)
		return
	}

	c.JSON(http.StatusOK, dto.LoginResponse{
		Success: true,
		Token:   token,
		Role:    "ADMIN",
	})
}
