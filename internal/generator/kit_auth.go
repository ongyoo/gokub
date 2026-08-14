package generator

import "fmt"

// kitAuthCoreFile returns the framework-agnostic JWT verification package used
// by the per-framework RequireAuth middleware.
func kitAuthCoreFile() string {
	return `package auth

import (
	"errors"
	"os"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

// ErrUnauthorized is returned when a bearer token is missing or invalid.
var ErrUnauthorized = errors.New("unauthorized")

// Verify validates an "Authorization: Bearer <token>" header value (HMAC-signed
// with JWT_SECRET) and returns the token subject claim.
func Verify(header string) (string, error) {
	const prefix = "Bearer "
	if !strings.HasPrefix(header, prefix) {
		return "", ErrUnauthorized
	}
	raw := strings.TrimSpace(header[len(prefix):])
	if raw == "" {
		return "", ErrUnauthorized
	}
	token, err := jwt.Parse(raw, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, ErrUnauthorized
		}
		return []byte(secret()), nil
	})
	if err != nil || !token.Valid {
		return "", ErrUnauthorized
	}
	sub, err := token.Claims.GetSubject()
	if err != nil {
		return "", ErrUnauthorized
	}
	return sub, nil
}

func secret() string {
	if s := os.Getenv("JWT_SECRET"); s != "" {
		return s
	}
	return "change-me"
}
`
}

// kitAuthMiddlewareFile returns the per-framework RequireAuth middleware that
// rejects requests without a valid bearer token and stores the subject.
func kitAuthMiddlewareFile(module, framework string) string {
	switch framework {
	case "fiber":
		return fmt.Sprintf(`package middleware

import (
	"net/http"

	"github.com/gofiber/fiber/v3"

	"%[1]s/pkg/auth"
)

// RequireAuth rejects requests without a valid bearer token (see pkg/auth).
func RequireAuth() fiber.Handler {
	return func(c fiber.Ctx) error {
		sub, err := auth.Verify(c.Get("Authorization"))
		if err != nil {
			return c.Status(http.StatusUnauthorized).JSON(fiber.Map{"success": false, "message": "unauthorized"})
		}
		c.Locals("user_id", sub)
		return c.Next()
	}
}
`, module)
	case "fiber-v2":
		return fmt.Sprintf(`package middleware

import (
	"net/http"

	"github.com/gofiber/fiber/v2"

	"%[1]s/pkg/auth"
)

// RequireAuth rejects requests without a valid bearer token (see pkg/auth).
func RequireAuth() fiber.Handler {
	return func(c *fiber.Ctx) error {
		sub, err := auth.Verify(c.Get("Authorization"))
		if err != nil {
			return c.Status(http.StatusUnauthorized).JSON(fiber.Map{"success": false, "message": "unauthorized"})
		}
		c.Locals("user_id", sub)
		return c.Next()
	}
}
`, module)
	case "echo":
		return fmt.Sprintf(`package middleware

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"%[1]s/pkg/auth"
)

// RequireAuth rejects requests without a valid bearer token (see pkg/auth).
func RequireAuth() echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			sub, err := auth.Verify(c.Request().Header.Get("Authorization"))
			if err != nil {
				return c.JSON(http.StatusUnauthorized, map[string]any{"success": false, "message": "unauthorized"})
			}
			c.Set("user_id", sub)
			return next(c)
		}
	}
}
`, module)
	default: // gin
		return fmt.Sprintf(`package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"

	"%[1]s/pkg/auth"
)

// RequireAuth rejects requests without a valid bearer token (see pkg/auth).
func RequireAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		sub, err := auth.Verify(c.GetHeader("Authorization"))
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "message": "unauthorized"})
			return
		}
		c.Set("user_id", sub)
		c.Next()
	}
}
`, module)
	}
}
