// internal/auth/jwt.go
package auth

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

var cachedSecret []byte

// 获取并缓存JWT签名的密钥
func jwtSecret() []byte {
	if cachedSecret != nil {
		return cachedSecret
	}
	// 优先从环境变量读取管理员/部署环境配好的固定密钥这就是我们前面聊的“服务器手里保管的密钥”）
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		b := make([]byte, 32)
		// 兜底生成随机密钥
		if _, err := rand.Read(b); err != nil {
			log.Printf("FATAL: cannot generate JWT secret: %v", err)
			// 转成 []byte 字节切片返回
			cachedSecret = []byte("fallback-unsafe-key-change-me")
			return cachedSecret
		}
		secret = hex.EncodeToString(b)
		log.Printf("WARNING: JWT_SECRET not set, generated random key. All tokens invalid on restart.")
	}
	cachedSecret = []byte(secret)
	return cachedSecret
}

// 定义token
type Claims struct {
	AccountID            uint   `json:"account_id"`
	Username             string `json:"username"`
	jwt.RegisteredClaims        // exp / iat / nbf
}

// 生成Access Token
func GenerateToken(accountID uint, username string) (string, error) {
	now := time.Now()

	claims := Claims{
		AccountID: accountID,
		Username:  username,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(now.Add(15 * time.Minute)), // 定义JWT过期时间
			IssuedAt:  jwt.NewNumericDate(now),                       // 签发时间
			NotBefore: jwt.NewNumericDate(now),                       // 生效时间（不早于 now）
		},
	}
	// 使用 jwt.SigningMethodHS256 对称签名算法创建 Token，
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	// 再用 jwtSecret() 拿到的密钥调用 .SignedString(...) 算出最终签名并返回字符串。
	return token.SignedString(jwtSecret())
}

// // 生成Refresh Token
func GenerateRefreshToken(accountID uint) (string, error) {
	b := make([]byte, 32)
	// 没有把 Refresh Token 做成 JWT，而是用 crypto/rand 生成 32 字节真随机数并转成十六进制字符串。
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// 解析 JWT, 验证签名 + 查有效期 + 读身份
func ParseToken(tokenString string) (*Claims, error) {
	// 先检查 token.Method 是否为空，以及签名算法是不是预期的 "HS256"
	token, err := jwt.ParseWithClaims(
		tokenString,
		&Claims{},
		func(token *jwt.Token) (interface{}, error) {
			if token.Method == nil || token.Method.Alg() != jwt.SigningMethodHS256.Alg() {
				return nil, errors.New("unexpected signing method")
			}
			return jwtSecret(), nil
		},
	)
	if err != nil {
		return nil, err
	}

	claims, ok := token.Claims.(*Claims)
	// 检查 !token.Valid（这会顺带校验 ExpiresAt 是否已过期、NotBefore 是否还没到生效时间等标准时间规则）
	if !ok || !token.Valid {
		return nil, jwt.ErrTokenInvalidClaims
	}

	return claims, nil
}
