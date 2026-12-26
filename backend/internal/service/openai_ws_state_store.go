package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	openAIWSResponseAccountCachePrefix = "openai:response:"
	openAIHTTPResponseOwnerUserPrefix  = "openai:http-response-owner:user:"
	openAIHTTPResponseOwnerKeyPrefix   = "openai:http-response-owner:key:"
	openAIWSStateStoreCleanupInterval  = time.Minute
	openAIWSStateStoreCleanupMaxPerMap = 512
	openAIWSStateStoreMaxEntriesPerMap = 65536
	openAIWSStateStoreRedisTimeout     = 3 * time.Second
)

type openAIWSBinding[T any] struct {
	value     T
	expiresAt time.Time
}

type openAIWSBindings[T any] struct {
	mu      sync.RWMutex
	entries map[string]openAIWSBinding[T]
}

func newOpenAIWSBindings[T any](size int) openAIWSBindings[T] {
	return openAIWSBindings[T]{entries: make(map[string]openAIWSBinding[T], size)}
}

func (b *openAIWSBindings[T]) set(key string, value T, expiresAt time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ensureBindingCapacity(b.entries, key, openAIWSStateStoreMaxEntriesPerMap)
	b.entries[key] = openAIWSBinding[T]{value: value, expiresAt: expiresAt}
}

func (b *openAIWSBindings[T]) lookup(key string) (openAIWSBinding[T], bool) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	binding, ok := b.entries[key]
	return binding, ok
}

func (b *openAIWSBindings[T]) remove(key string) {
	if key == "" {
		return
	}
	b.mu.Lock()
	delete(b.entries, key)
	b.mu.Unlock()
}

func (b *openAIWSBindings[T]) cleanup(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	scanned := 0
	for key, binding := range b.entries {
		if now.After(binding.expiresAt) {
			delete(b.entries, key)
		}
		scanned++
		if scanned >= openAIWSStateStoreCleanupMaxPerMap {
			break
		}
	}
}

// openAIWSInvalidEncryptedDigestsPerSession 是单会话摘要集合的存储自保护上限。
// 超出后新增摘要被忽略，仅退化为"该项下次仍触发一次上游拒绝后的常规 recovery"，
// 不影响正确性。
const openAIWSInvalidEncryptedDigestsPerSession = 512

// OpenAIWSStateStore 管理 WSv2 的粘连状态。
// - response_id -> account_id 用于续链路由
// - response_id -> conn_id 用于连接内上下文复用
//
// response_id -> account_id 优先走 GatewayCache（Redis），同时维护本地热缓存。
// response_id -> conn_id 仅在本进程内有效。
type OpenAIWSStateStore interface {
	BindResponseAccount(ctx context.Context, groupID int64, responseID string, accountID int64, ttl time.Duration) error
	GetResponseAccount(ctx context.Context, groupID int64, responseID string) (int64, error)
	DeleteResponseAccount(ctx context.Context, groupID int64, responseID string) error
	BindHTTPResponseOwner(ctx context.Context, groupID int64, responseID string, userID, apiKeyID int64, ttl time.Duration) error
	GetHTTPResponseOwner(ctx context.Context, groupID int64, responseID string) (userID, apiKeyID int64, found bool, err error)

	BindResponseConn(responseID, connID string, ttl time.Duration)
	GetResponseConn(responseID string) (string, bool)
	DeleteResponseConn(responseID string)

	BindSessionTurnState(groupID int64, sessionHash, turnState string, ttl time.Duration)
	GetSessionTurnState(groupID int64, sessionHash string) (string, bool)
	DeleteSessionTurnState(groupID int64, sessionHash string)

	BindSessionConn(groupID int64, sessionHash, connID string, ttl time.Duration)
	GetSessionConn(groupID int64, sessionHash string) (string, bool)
	DeleteSessionConn(groupID int64, sessionHash string)

	// invalid_encrypted_content lineage：按会话记录已被上游拒绝的
	// encrypted_content 摘要，后续 turn 进场时仅剥离命中项，避免同一失效
	// 密文随客户端历史反复触发"整包被拒→剥离→重试/重连"。仅进程内有效。
	MarkSessionInvalidEncryptedContent(groupID int64, sessionHash string, digests []string, ttl time.Duration)
	GetSessionInvalidEncryptedContentDigests(groupID int64, sessionHash string) map[string]struct{}
	// HasAnySessionInvalidEncryptedContent 是热路径快速探测：全局无记录时
	// 调用方可跳过会话哈希计算与摘要匹配。
	HasAnySessionInvalidEncryptedContent() bool
}

type defaultOpenAIWSStateStore struct {
	cache GatewayCache

	responseToAccount       openAIWSBindings[int64]
	responseOwners          openAIWSBindings[openAIHTTPResponseOwner]
	responseToConn          openAIWSBindings[string]
	sessionToTurnState      openAIWSBindings[string]
	sessionToConn           openAIWSBindings[string]
	sessionInvalidEncrypted openAIWSBindings[map[string]struct{}]

	lastCleanupUnixNano atomic.Int64
}

// NewOpenAIWSStateStore 创建默认 WS 状态存储。
func NewOpenAIWSStateStore(cache GatewayCache) OpenAIWSStateStore {
	store := &defaultOpenAIWSStateStore{
		cache:                   cache,
		responseToAccount:       newOpenAIWSBindings[int64](256),
		responseOwners:          newOpenAIWSBindings[openAIHTTPResponseOwner](256),
		responseToConn:          newOpenAIWSBindings[string](256),
		sessionToTurnState:      newOpenAIWSBindings[string](256),
		sessionToConn:           newOpenAIWSBindings[string](256),
		sessionInvalidEncrypted: newOpenAIWSBindings[map[string]struct{}](0),
	}
	store.lastCleanupUnixNano.Store(time.Now().UnixNano())
	return store
}

func (s *defaultOpenAIWSStateStore) BindHTTPResponseOwner(ctx context.Context, groupID int64, responseID string, userID, apiKeyID int64, ttl time.Duration) error {
	id := normalizeOpenAIWSResponseID(responseID)
	if id == "" || userID <= 0 || apiKeyID <= 0 {
		return nil
	}
	ttl = normalizeOpenAIWSTTL(ttl)
	s.maybeCleanup()

	mapKey := openAIWSResponseAccountMapKey(groupID, id)
	s.responseOwners.set(mapKey, openAIHTTPResponseOwner{userID: userID, apiKeyID: apiKeyID}, time.Now().Add(ttl))

	if s.cache == nil {
		return nil
	}
	cacheCtx, cancel := withOpenAIWSStateStoreRedisTimeout(ctx)
	defer cancel()
	if err := s.cache.SetSessionAccountID(cacheCtx, groupID, openAIResponseCacheKey(openAIHTTPResponseOwnerUserPrefix, id), userID, ttl); err != nil {
		return err
	}
	return s.cache.SetSessionAccountID(cacheCtx, groupID, openAIResponseCacheKey(openAIHTTPResponseOwnerKeyPrefix, id), apiKeyID, ttl)
}

func (s *defaultOpenAIWSStateStore) GetHTTPResponseOwner(ctx context.Context, groupID int64, responseID string) (int64, int64, bool, error) {
	id := normalizeOpenAIWSResponseID(responseID)
	if id == "" {
		return 0, 0, false, nil
	}
	s.maybeCleanup()

	now := time.Now()
	mapKey := openAIWSResponseAccountMapKey(groupID, id)
	if binding, ok := s.responseOwners.lookup(mapKey); ok && now.Before(binding.expiresAt) {
		return binding.value.userID, binding.value.apiKeyID, true, nil
	}

	if s.cache == nil {
		return 0, 0, false, nil
	}
	cacheCtx, cancel := withOpenAIWSStateStoreRedisTimeout(ctx)
	defer cancel()
	userID, err := s.cache.GetSessionAccountID(cacheCtx, groupID, openAIResponseCacheKey(openAIHTTPResponseOwnerUserPrefix, id))
	if err != nil || userID <= 0 {
		return 0, 0, false, err
	}
	apiKeyID, err := s.cache.GetSessionAccountID(cacheCtx, groupID, openAIResponseCacheKey(openAIHTTPResponseOwnerKeyPrefix, id))
	if err != nil || apiKeyID <= 0 {
		return 0, 0, false, err
	}

	s.responseOwners.set(mapKey, openAIHTTPResponseOwner{userID: userID, apiKeyID: apiKeyID}, now.Add(time.Minute))
	return userID, apiKeyID, true, nil
}

func (s *defaultOpenAIWSStateStore) BindResponseAccount(ctx context.Context, groupID int64, responseID string, accountID int64, ttl time.Duration) error {
	id := normalizeOpenAIWSResponseID(responseID)
	if id == "" || accountID <= 0 {
		return nil
	}
	ttl = normalizeOpenAIWSTTL(ttl)
	s.maybeCleanup()

	expiresAt := time.Now().Add(ttl)
	mapKey := openAIWSResponseAccountMapKey(groupID, id)
	s.responseToAccount.set(mapKey, accountID, expiresAt)

	if s.cache == nil {
		return nil
	}
	cacheKey := openAIWSResponseAccountCacheKey(id)
	cacheCtx, cancel := withOpenAIWSStateStoreRedisTimeout(ctx)
	defer cancel()
	return s.cache.SetSessionAccountID(cacheCtx, groupID, cacheKey, accountID, ttl)
}

func (s *defaultOpenAIWSStateStore) GetResponseAccount(ctx context.Context, groupID int64, responseID string) (int64, error) {
	id := normalizeOpenAIWSResponseID(responseID)
	if id == "" {
		return 0, nil
	}
	s.maybeCleanup()

	now := time.Now()
	mapKey := openAIWSResponseAccountMapKey(groupID, id)
	if binding, ok := s.responseToAccount.lookup(mapKey); ok && now.Before(binding.expiresAt) {
		return binding.value, nil
	}

	if s.cache == nil {
		return 0, nil
	}

	cacheKey := openAIWSResponseAccountCacheKey(id)
	cacheCtx, cancel := withOpenAIWSStateStoreRedisTimeout(ctx)
	defer cancel()
	accountID, err := s.cache.GetSessionAccountID(cacheCtx, groupID, cacheKey)
	if err != nil || accountID <= 0 {
		// 缓存读取失败不阻断主流程，按未命中降级。
		return 0, nil
	}
	return accountID, nil
}

func (s *defaultOpenAIWSStateStore) DeleteResponseAccount(ctx context.Context, groupID int64, responseID string) error {
	id := normalizeOpenAIWSResponseID(responseID)
	if id == "" {
		return nil
	}
	s.responseToAccount.remove(openAIWSResponseAccountMapKey(groupID, id))

	if s.cache == nil {
		return nil
	}
	cacheCtx, cancel := withOpenAIWSStateStoreRedisTimeout(ctx)
	defer cancel()
	return s.cache.DeleteSessionAccountID(cacheCtx, groupID, openAIWSResponseAccountCacheKey(id))
}

func (s *defaultOpenAIWSStateStore) bindString(bindings *openAIWSBindings[string], key, value string, ttl time.Duration) {
	value = strings.TrimSpace(value)
	if key == "" || value == "" {
		return
	}
	s.maybeCleanup()
	bindings.set(key, value, time.Now().Add(normalizeOpenAIWSTTL(ttl)))
}

func (s *defaultOpenAIWSStateStore) getString(bindings *openAIWSBindings[string], key string) (string, bool) {
	if key == "" {
		return "", false
	}
	s.maybeCleanup()
	now := time.Now()
	binding, ok := bindings.lookup(key)
	if !ok || now.After(binding.expiresAt) {
		return "", false
	}
	return binding.value, true
}

func (s *defaultOpenAIWSStateStore) BindResponseConn(responseID, connID string, ttl time.Duration) {
	s.bindString(&s.responseToConn, normalizeOpenAIWSResponseID(responseID), connID, ttl)
}

func (s *defaultOpenAIWSStateStore) GetResponseConn(responseID string) (string, bool) {
	return s.getString(&s.responseToConn, normalizeOpenAIWSResponseID(responseID))
}

func (s *defaultOpenAIWSStateStore) DeleteResponseConn(responseID string) {
	s.responseToConn.remove(normalizeOpenAIWSResponseID(responseID))
}

func (s *defaultOpenAIWSStateStore) BindSessionTurnState(groupID int64, sessionHash, turnState string, ttl time.Duration) {
	s.bindString(&s.sessionToTurnState, openAIWSSessionTurnStateKey(groupID, sessionHash), turnState, ttl)
}

func (s *defaultOpenAIWSStateStore) GetSessionTurnState(groupID int64, sessionHash string) (string, bool) {
	return s.getString(&s.sessionToTurnState, openAIWSSessionTurnStateKey(groupID, sessionHash))
}

func (s *defaultOpenAIWSStateStore) DeleteSessionTurnState(groupID int64, sessionHash string) {
	s.sessionToTurnState.remove(openAIWSSessionTurnStateKey(groupID, sessionHash))
}

func (s *defaultOpenAIWSStateStore) BindSessionConn(groupID int64, sessionHash, connID string, ttl time.Duration) {
	s.bindString(&s.sessionToConn, openAIWSSessionTurnStateKey(groupID, sessionHash), connID, ttl)
}

func (s *defaultOpenAIWSStateStore) GetSessionConn(groupID int64, sessionHash string) (string, bool) {
	return s.getString(&s.sessionToConn, openAIWSSessionTurnStateKey(groupID, sessionHash))
}

func (s *defaultOpenAIWSStateStore) DeleteSessionConn(groupID int64, sessionHash string) {
	s.sessionToConn.remove(openAIWSSessionTurnStateKey(groupID, sessionHash))
}

func (s *defaultOpenAIWSStateStore) MarkSessionInvalidEncryptedContent(groupID int64, sessionHash string, digests []string, ttl time.Duration) {
	key := openAIWSSessionTurnStateKey(groupID, sessionHash)
	if key == "" || len(digests) == 0 {
		return
	}
	ttl = normalizeOpenAIWSTTL(ttl)
	s.maybeCleanup()

	now := time.Now()
	overflowed := 0
	bindings := &s.sessionInvalidEncrypted
	bindings.mu.Lock()
	ensureBindingCapacity(bindings.entries, key, openAIWSStateStoreMaxEntriesPerMap)
	binding := bindings.entries[key]
	if binding.value == nil || now.After(binding.expiresAt) {
		binding.value = make(map[string]struct{}, len(digests))
	}
	for _, digest := range digests {
		digest = strings.TrimSpace(digest)
		if digest == "" {
			continue
		}
		if len(binding.value) >= openAIWSInvalidEncryptedDigestsPerSession {
			if _, exists := binding.value[digest]; !exists {
				overflowed++
			}
			continue
		}
		binding.value[digest] = struct{}{}
	}
	binding.expiresAt = now.Add(ttl)
	bindings.entries[key] = binding
	bindings.mu.Unlock()

	// HasAny/Get 在每个 OpenAI 请求热路径上抢同一把锁，日志 IO 必须在锁外。
	if overflowed > 0 {
		logOpenAIWSModeInfo(
			"invalid_encrypted_lineage_capacity_overflow dropped_digests=%d capacity=%d",
			overflowed,
			openAIWSInvalidEncryptedDigestsPerSession,
		)
	}
}

func (s *defaultOpenAIWSStateStore) GetSessionInvalidEncryptedContentDigests(groupID int64, sessionHash string) map[string]struct{} {
	key := openAIWSSessionTurnStateKey(groupID, sessionHash)
	if key == "" {
		return nil
	}
	s.maybeCleanup()

	now := time.Now()
	bindings := &s.sessionInvalidEncrypted
	bindings.mu.RLock()
	defer bindings.mu.RUnlock()
	binding := bindings.entries[key]
	if now.After(binding.expiresAt) || len(binding.value) == 0 {
		return nil
	}
	return maps.Clone(binding.value)
}

func (s *defaultOpenAIWSStateStore) HasAnySessionInvalidEncryptedContent() bool {
	bindings := &s.sessionInvalidEncrypted
	bindings.mu.RLock()
	defer bindings.mu.RUnlock()
	return len(bindings.entries) > 0
}

func (s *defaultOpenAIWSStateStore) maybeCleanup() {
	if s == nil {
		return
	}
	now := time.Now()
	last := time.Unix(0, s.lastCleanupUnixNano.Load())
	if now.Sub(last) < openAIWSStateStoreCleanupInterval {
		return
	}
	if !s.lastCleanupUnixNano.CompareAndSwap(last.UnixNano(), now.UnixNano()) {
		return
	}

	// 增量限额清理，避免高规模下一次性全量扫描导致长时间阻塞。
	s.responseToAccount.cleanup(now)
	s.responseOwners.cleanup(now)
	s.responseToConn.cleanup(now)
	s.sessionToTurnState.cleanup(now)
	s.sessionToConn.cleanup(now)
	s.sessionInvalidEncrypted.cleanup(now)
}

func ensureBindingCapacity[T any](bindings map[string]T, incomingKey string, maxEntries int) {
	if len(bindings) < maxEntries || maxEntries <= 0 {
		return
	}
	if _, exists := bindings[incomingKey]; exists {
		return
	}
	// 固定上限保护：淘汰任意一项，优先保证内存有界。
	for key := range bindings {
		delete(bindings, key)
		return
	}
}

func normalizeOpenAIWSResponseID(responseID string) string {
	return strings.TrimSpace(responseID)
}

func openAIWSResponseAccountCacheKey(responseID string) string {
	return openAIResponseCacheKey(openAIWSResponseAccountCachePrefix, responseID)
}

func openAIResponseCacheKey(prefix, responseID string) string {
	sum := sha256.Sum256([]byte(responseID))
	return prefix + hex.EncodeToString(sum[:])
}

// openAIWSResponseAccountMapKey 本地热缓存按分组隔离的 key，与 Redis 层保持一致，避免跨组命中。
func openAIWSResponseAccountMapKey(groupID int64, responseID string) string {
	return fmt.Sprintf("%d:%s", groupID, responseID)
}

func normalizeOpenAIWSTTL(ttl time.Duration) time.Duration {
	if ttl <= 0 {
		return time.Hour
	}
	return ttl
}

func openAIWSSessionTurnStateKey(groupID int64, sessionHash string) string {
	hash := strings.TrimSpace(sessionHash)
	if hash == "" {
		return ""
	}
	return fmt.Sprintf("%d:%s", groupID, hash)
}

func withOpenAIWSStateStoreRedisTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithTimeout(ctx, openAIWSStateStoreRedisTimeout)
}
