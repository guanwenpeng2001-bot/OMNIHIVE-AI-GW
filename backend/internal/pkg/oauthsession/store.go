// Package oauthsession manages temporary OAuth sessions in memory.
package oauthsession

import (
	"sync"
	"time"
)

type Store[T any] struct {
	mu        sync.RWMutex
	sessions  map[string]*T
	createdAt func(*T) time.Time
	ttl       time.Duration
	stopOnce  sync.Once
	stopCh    chan struct{}
}

func New[T any](ttl time.Duration, createdAt func(*T) time.Time) *Store[T] {
	store := &Store[T]{
		sessions:  make(map[string]*T),
		createdAt: createdAt,
		ttl:       ttl,
		stopCh:    make(chan struct{}),
	}
	go store.cleanup()
	return store
}

func (s *Store[T]) Set(id string, session *T) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[id] = session
}

func (s *Store[T]) Get(id string) (*T, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	session, ok := s.sessions[id]
	if !ok || s.expired(session) {
		return nil, false
	}
	return session, true
}

func (s *Store[T]) Delete(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, id)
}

func (s *Store[T]) Stop() {
	s.stopOnce.Do(func() { close(s.stopCh) })
}

func (s *Store[T]) expired(session *T) bool {
	return time.Since(s.createdAt(session)) > s.ttl
}

func (s *Store[T]) cleanup() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.mu.Lock()
			for id, session := range s.sessions {
				if s.expired(session) {
					delete(s.sessions, id)
				}
			}
			s.mu.Unlock()
		}
	}
}
