package jwt

import (
	"context"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"feedsystem_video_go/internal/account"
	"feedsystem_video_go/internal/auth"
	rediscache "feedsystem_video_go/internal/middleware/redis"

	"github.com/gin-gonic/gin"
)

// 必须登录
// JWTAuth check jwt token and ensure it matches the currently stored token.
func JWTAuth(accountRepo *account.AccountRepository, cache *rediscache.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 从 HTTP 请求头中取出 Token
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing authorization header"})
			return
		}
		// 校验格式：按空格最多拆成两部分（通常是 Bearer <token>）。
		// 如果拆出来不是两段，或者第一段不等于 "Bearer"（EqualFold 是不区分大小写对比），直接拦截返回 401
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid authorization header"})
			return
		}
		// 取出真正的 JWT 字符串
		tokenString := parts[1]
		// 调用 auth.ParseToken 验证 JWT
		claims, err := auth.ParseToken(tokenString)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}
		// 核对服务端当前有效状态。到这里说明 JWT 本身是真的、没过期；
		// 接着把 c、claims、tokenString、accountRepo、cache 交给 check，去 Redis / MySQL 里比对它是不是当前最新有效的 Token，
		// 通过后把用户信息塞进 c 并放行给后面的业务 handler
		check(c, claims, tokenString, accountRepo, cache)
	}
}

// 可选登录
func SoftJWTAuth(accountRepo *account.AccountRepository, cache *rediscache.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 从 HTTP 请求头中取出 Token
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.Next()
			return
		}
		// 校验格式
		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid authorization header"})
			return
		}
		// 取出真正的 JWT 字符串
		tokenString := parts[1]
		// 调用 auth.ParseToken 验证 JWT
		claims, err := auth.ParseToken(tokenString)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid or expired token"})
			return
		}

		check(c, claims, tokenString, accountRepo, cache)
	}
}

// 检查 Redis / MySQL 中的 Token 状态
func check(c *gin.Context, claims *auth.Claims, tokenString string, accountRepo *account.AccountRepository, cache *rediscache.Client) {
	key := cache.Key("account:%d", claims.AccountID)

	// 先查 Redis
	if cache != nil {
		cacheCtx, cancel := context.WithTimeout(c.Request.Context(), 50*time.Millisecond)
		defer cancel()
		// Middleware 检查 Token 是否被注销
		b, err := cache.GetBytes(cacheCtx, key)
		// 缓存命中
		if err == nil {
			// 然后比较缓存中的token b和客户端请求头里带来的token tokenString是否一致
			if string(b) != tokenString {
				// 如果不一致，说明客户端请求头里带来的token tokenString已经被注销了，返回 401 Unauthorized 拒绝访问
				// 不一致就说明客户端拿的是一张旧票/已作废的票（比如用户退出登录清掉了/改了密码或重新登录签发了新 Token，Redis 里的记录已经变了）
				c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "token has been revoked"})
				return
			}
			// 把用户身份放进 Gin Context
			// 通过 c.Set("accountID", claims.AccountID) 和 c.Set("username", claims.Username) 
			// 把它们存进 c，后面的 Handler（比如改名、改资料、传头像）就不用再自己解析一遍 Token，
			// 直接从 c.Get("accountID") 就能知道“是哪个用户在操作”。
			c.Set("accountID", claims.AccountID)
			c.Set("username", claims.Username)
			// 继续执行 Handler
			c.Next()
			return
		}
	}

	// Redis 故障/未启用：查 DB 兜底
	accountInfo, err := accountRepo.FindByID(c.Request.Context(), claims.AccountID)
	// 如果查库出错、库里存的 Token 为空,同样返回 401 Unauthorized 拒绝访问
	if err != nil || accountInfo.Token == "" || accountInfo.Token != tokenString {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "token has been revoked"})
		return
	}

	if cache != nil {
		cacheCtx, cancel := context.WithTimeout(c.Request.Context(), 50*time.Millisecond)
		defer cancel()
		// 如果 cache != nil，就用cache.SetBytes(...)把合法的 tokenString 写回 Redis
		if err := cache.SetBytes(cacheCtx, key, []byte(tokenString), 24*time.Hour); err != nil {
			log.Printf("failed to set cache: %v", err)
		}
	}
	// 最后把 accountID、username 存入 Gin Context，调用 c.Next() 继续执行后面的业务逻辑。
	c.Set("accountID", claims.AccountID)
	c.Set("username", claims.Username)
	c.Next()

}

// 将用户身份放入 Gin Context
func GetAccountID(c *gin.Context) (uint, error) {
	uidValue, exists := c.Get("accountID")
	if !exists {
		return 0, errors.New("accountID not found")
	}

	accountID, ok := uidValue.(uint)
	if !ok {
		return 0, errors.New("accountID has invalid type")
	}

	return accountID, nil
}

func GetUsername(c *gin.Context) (string, error) {
	val, exists := c.Get("username")
	if !exists {
		return "", errors.New("username not found")
	}

	username, ok := val.(string)
	if !ok {
		return "", errors.New("username has invalid type")
	}

	return username, nil
}
