package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/pkg/logger"
	"github.com/gin-gonic/gin"
)

// CyberSessionBlockStore 是 cyber 会话屏蔽表的存取接口。
// repository 层 gatewayCache 附带实现（类型断言探测接入，不改 GatewayCache
// 共享接口）；测试 stub 不实现时屏蔽能力自动降级关闭。
type CyberSessionBlockStore interface {
	SetCyberSessionBlocked(ctx context.Context, block CyberSessionBlock, ttl time.Duration) error
	// CyberSessionTranscriptLengths returns the recorded transcript block
	// lengths of the API key, or none when the source scope is inactive.
	CyberSessionTranscriptLengths(ctx context.Context, apiKeyID int64, scopeKey string) ([]int, error)
	FindCyberSessionBlocked(ctx context.Context, keys []string) (string, error)
}

// CyberSessionIdentityResolution is the non-sensitive result used by gateway
// admission and WebSocket connection binding. BlockKey and LookupKeys are
// one-way hashes; the client-provided identity is never exposed.
type CyberSessionIdentityResolution struct {
	Metadata   OpenAIClientSessionIdentityMetadata
	BlockKey   string
	LookupKeys []string
	Inherited  bool
}

// CyberSessionBlock is one cyber hit to persist. Keys are exact block keys;
// TranscriptLengths records the history length of each transcript key among
// them and, like ScopeKey, is only meaningful for transcript matching.
type CyberSessionBlock struct {
	APIKeyID          int64
	ScopeKey          string
	Keys              []string
	TranscriptLengths []int
}

func (r CyberSessionIdentityResolution) Resolved() bool {
	return r.Metadata.Status == OpenAIClientSessionIdentityResolved && r.BlockKey != ""
}

// InheritCyberSessionIdentity marks an already-resolved identity as inherited
// from the current WebSocket connection. It does not alter the key namespace.
func InheritCyberSessionIdentity(bound CyberSessionIdentityResolution) CyberSessionIdentityResolution {
	if !bound.Resolved() {
		return bound
	}
	bound.Metadata.Source = OpenAIClientSessionIdentitySourceConnection
	bound.Inherited = true
	bound.LookupKeys = append([]string(nil), bound.LookupKeys...)
	return bound
}

// ResolveCyberSessionIdentity derives a typed, API-key-scoped hash and lookup
// keys without exposing the raw client identity.
func ResolveCyberSessionIdentity(apiKeyID int64, c *gin.Context, body []byte) CyberSessionIdentityResolution {
	resolution := resolveOpenAIClientSessionIdentity(c, body)
	if resolution.metadata.Status == OpenAIClientSessionIdentityMissing && c != nil && c.Request != nil {
		// Claude Code can use the Messages endpoint or a Claude model through
		// Chat/Responses. Never let these hints override conflicting OpenAI IDs.
		group := apiKeyGroup(getAPIKeyFromContext(c))
		if c.Request.URL != nil && strings.HasSuffix(strings.TrimSuffix(c.Request.URL.Path, "/"), "/messages") ||
			group != nil && group.Platform == PlatformAnthropic || isClaudeModelName(openAIRequestPayloadView(body).Get("model").String()) {
			if session := ClaudeCodeSessionIDFromHeader(c); session != "" {
				resolution = resolvedOpenAIClientSessionIdentity("claude_session", session, OpenAIClientSessionIdentitySourceHeader)
			} else if parsed := ParseMetadataUserID(openAIRequestPayloadView(body).Get("metadata.user_id").String()); parsed != nil {
				if session := sanitizeSessionID(parsed.SessionID); session != "" {
					resolution = resolvedOpenAIClientSessionIdentity("claude_session", session, OpenAIClientSessionIdentitySourceBody)
				}
			}
		}
	}
	result := CyberSessionIdentityResolution{Metadata: resolution.metadata}
	if apiKeyID <= 0 || resolution.metadata.Status != OpenAIClientSessionIdentityResolved {
		return result
	}
	result.BlockKey = cyberSessionExplicitBlockKeyForIdentity(apiKeyID, resolution.identity)
	if resolution.identity.kind == "claude_session" {
		result.LookupKeys = []string{result.BlockKey}
	} else {
		// Only OpenAI identities had untyped v2 keys. Read them until expiry.
		legacyRaw := "cyber-explicit-session:v2|api_key=" + strconv.FormatInt(apiKeyID, 10) + "|session=" + resolution.identity.value
		legacySum := sha256.Sum256([]byte(legacyRaw))
		result.LookupKeys = []string{result.BlockKey, hex.EncodeToString(legacySum[:])}
	}
	return result
}

// CyberSessionExplicitBlockKey accepts explicit conversation identities only.
// Cache/affinity hints and transcript similarity are not session identities.
func CyberSessionExplicitBlockKey(apiKeyID int64, c *gin.Context, body []byte) string {
	return ResolveCyberSessionIdentity(apiKeyID, c, body).BlockKey
}

func cyberSessionExplicitBlockKeyForIdentity(apiKeyID int64, identity openAIClientSessionIdentity) string {
	raw := "cyber-explicit-session:v3|api_key=" + strconv.FormatInt(apiKeyID, 10) + "|kind=" + identity.kind + "|id=" + identity.value
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// CyberSessionScopeKey is a coarse, non-blocking fingerprint used only to
// avoid transcript parsing and MGET for sources that never produced a hit.
func CyberSessionScopeKey(apiKeyID int64, clientIP, userAgent string) string {
	if apiKeyID <= 0 {
		return ""
	}
	raw := "cyber-scope:v1|api_key=" + strconv.FormatInt(apiKeyID, 10) +
		"|ip=" + strings.TrimSpace(clientIP) +
		"|ua=" + NormalizeSessionUserAgent(userAgent)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// cyberSessionBlockStore 探测 cache 是否具备屏蔽存储能力。
// 注意：若未来以装饰器包装 GatewayCache（如日志/指标装饰器），该装饰器必须同时实现
// CyberSessionBlockStore，否则会话屏蔽能力将静默降级关闭
// （编译断言 var _ service.CyberSessionBlockStore = (*gatewayCache)(nil) 只覆盖
// *gatewayCache 本体，无法覆盖其外层包装）。
func (s *OpenAIGatewayService) cyberSessionBlockStore() CyberSessionBlockStore {
	if s == nil || s.cache == nil {
		return nil
	}
	store, ok := s.cache.(CyberSessionBlockStore)
	if !ok {
		return nil
	}
	return store
}

// CyberSessionBlockRuntime 返回 (开关, TTL)。开关默认关。
// 委托给 SettingService.GetCyberSessionBlockRuntime，进程内缓存避免热路径 DB 往返。
func (s *OpenAIGatewayService) CyberSessionBlockRuntime(ctx context.Context) (bool, time.Duration) {
	if s == nil || s.settingService == nil {
		return false, time.Hour
	}
	return s.settingService.GetCyberSessionBlockRuntime(ctx)
}

// CyberSessionIdentityStrictEnabled reports whether requests without a
// trustworthy explicit identity must be rejected. The setting is default-off
// and only takes effect while cyber session blocking itself is enabled.
func (s *OpenAIGatewayService) CyberSessionIdentityStrictEnabled(ctx context.Context) bool {
	if s == nil || s.settingService == nil {
		return false
	}
	return s.settingService.GetCyberSessionIdentityStrictEnabled(ctx)
}

// MarkCyberSessionBlocked 把会话写入屏蔽表（写入点：cyber 命中后）。
// 开关关闭、key 为空或存储不可用时静默跳过。
func (s *OpenAIGatewayService) MarkCyberSessionBlocked(ctx context.Context, block CyberSessionBlock) {
	if s == nil || len(block.Keys) == 0 {
		return
	}
	enabled, ttl := s.CyberSessionBlockRuntime(ctx)
	if !enabled {
		return
	}
	store := s.cyberSessionBlockStore()
	if store == nil {
		return
	}
	if err := store.SetCyberSessionBlocked(ctx, block, ttl); err != nil {
		logger.LegacyPrintf("service.openai_gateway", "cyber session block write failed: err=%v", err)
	}
}

// FindCyberSessionBlockedForRequest prefers trustworthy explicit identities.
// Without one, exact recorded transcript prefixes provide upstream-compatible
// continuation matching; a distinct explicit identity never inherits a block
// solely because its source or transcript resembles another conversation.
func (s *OpenAIGatewayService) FindCyberSessionBlockedForRequest(ctx context.Context, apiKeyID int64, c *gin.Context, body []byte, clientIP string, userAgent string) string {
	enabled, _ := s.CyberSessionBlockRuntime(ctx)
	if !enabled || apiKeyID <= 0 {
		return ""
	}
	return findCyberSessionBlockedForRequest(ctx, s.cyberSessionBlockStore(), apiKeyID, c, body, clientIP, userAgent)
}

func findCyberSessionBlockedForRequest(ctx context.Context, store CyberSessionBlockStore, apiKeyID int64, c *gin.Context, body []byte, clientIP, userAgent string) string {
	if store == nil {
		return ""
	}
	if identity := ResolveCyberSessionIdentity(apiKeyID, c, body); identity.Resolved() {
		return findCyberSessionBlockedForIdentity(ctx, store, identity)
	}
	lengths, err := store.CyberSessionTranscriptLengths(ctx, apiKeyID, CyberSessionScopeKey(apiKeyID, clientIP, userAgent))
	if err != nil {
		logger.LegacyPrintf("service.openai_gateway", "cyber transcript lengths read failed: err=%v", err)
		return ""
	}
	keys := cyberSessionTranscriptKeysAt(apiKeyID, body, lengths)
	if len(keys) == 0 {
		return ""
	}
	key, err := store.FindCyberSessionBlocked(ctx, keys)
	if err != nil {
		logger.LegacyPrintf("service.openai_gateway", "cyber session block batch read failed: err=%v", err)
		return ""
	}
	return key
}

// FindCyberSessionBlockedForIdentity checks a pre-resolved identity. This lets
// WebSocket turns safely reuse a connection-bound identity without modifying
// the client payload or synthesizing request headers.
func (s *OpenAIGatewayService) FindCyberSessionBlockedForIdentity(ctx context.Context, identity CyberSessionIdentityResolution) string {
	enabled, _ := s.CyberSessionBlockRuntime(ctx)
	if !enabled {
		return ""
	}
	return findCyberSessionBlockedForIdentity(ctx, s.cyberSessionBlockStore(), identity)
}

func findCyberSessionBlockedForIdentity(ctx context.Context, store CyberSessionBlockStore, identity CyberSessionIdentityResolution) string {
	if store == nil || len(identity.LookupKeys) == 0 {
		return ""
	}
	matched, err := store.FindCyberSessionBlocked(ctx, identity.LookupKeys)
	if err != nil {
		logger.LegacyPrintf("service.openai_gateway", "cyber explicit session read failed: err=%v", err)
		return ""
	}
	return matched
}

func (s *GatewayService) cyberSessionBlockStore() CyberSessionBlockStore {
	if s == nil || s.cache == nil {
		return nil
	}
	store, ok := s.cache.(CyberSessionBlockStore)
	if !ok {
		return nil
	}
	return store
}

// CyberSessionBlockRuntime returns (enabled, ttl) for Anthropic/generic gateway paths.
func (s *GatewayService) CyberSessionBlockRuntime(ctx context.Context) (bool, time.Duration) {
	if s == nil || s.settingService == nil {
		return false, time.Hour
	}
	return s.settingService.GetCyberSessionBlockRuntime(ctx)
}

// CyberPolicyLogOnly reports whether the API key owner is on the cyber/safeguard allowlist.
func (s *GatewayService) CyberPolicyLogOnly(ctx context.Context, apiKey *APIKey) bool {
	return s != nil && apiKey != nil && s.settingService != nil && s.settingService.IsCyberPolicyUserAllowlisted(ctx, apiKey.UserID)
}

// MarkCyberSessionBlocked writes a blocked session entry from Anthropic/generic gateway paths.
func (s *GatewayService) MarkCyberSessionBlocked(ctx context.Context, block CyberSessionBlock) {
	if s == nil || len(block.Keys) == 0 {
		return
	}
	enabled, ttl := s.CyberSessionBlockRuntime(ctx)
	if !enabled {
		return
	}
	store := s.cyberSessionBlockStore()
	if store == nil {
		return
	}
	if err := store.SetCyberSessionBlocked(ctx, block, ttl); err != nil {
		logger.LegacyPrintf("service.gateway", "cyber session block write failed: err=%v", err)
	}
}

// FindCyberSessionBlockedForRequest checks whether the session is locally blocked on Anthropic/generic gateway paths.
func (s *GatewayService) FindCyberSessionBlockedForRequest(ctx context.Context, apiKeyID int64, c *gin.Context, body []byte, clientIP, userAgent string) string {
	enabled, _ := s.CyberSessionBlockRuntime(ctx)
	if !enabled || apiKeyID <= 0 {
		return ""
	}
	return findCyberSessionBlockedForRequest(ctx, s.cyberSessionBlockStore(), apiKeyID, c, body, clientIP, userAgent)
}
