package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type passwordResetRecord struct {
	UserID    string     `json:"user_id"`
	TokenHash string     `json:"token_hash"`
	ExpiresAt time.Time  `json:"expires_at"`
	UsedAt    *time.Time `json:"used_at,omitempty"`
}

type persistedUsersFile struct {
	Users          []StoredUser          `json:"users"`
	PasswordResets []passwordResetRecord `json:"password_resets,omitempty"`
}

type fileUserRepo struct {
	mu       sync.RWMutex
	dataPath string
	byID     map[string]StoredUser
	byEmail  map[string]string
	resets   map[string]passwordResetRecord
}

func newFileUserRepo(dataPath string) (*fileUserRepo, error) {
	r := &fileUserRepo{
		dataPath: strings.TrimSpace(dataPath),
		byID:     make(map[string]StoredUser),
		byEmail:  make(map[string]string),
		resets:   make(map[string]passwordResetRecord),
	}
	if r.dataPath != "" {
		if err := r.loadLocked(); err != nil {
			return nil, err
		}
	}
	return r, nil
}

func (r *fileUserRepo) Create(_ context.Context, rec StoredUser) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if _, exists := r.byEmail[rec.Email]; exists {
		return ErrEmailTaken
	}
	r.byID[rec.ID] = rec
	r.byEmail[rec.Email] = rec.ID

	if r.dataPath != "" {
		if err := r.saveLocked(); err != nil {
			delete(r.byID, rec.ID)
			delete(r.byEmail, rec.Email)
			return err
		}
	}
	return nil
}

func (r *fileUserRepo) FindByEmail(_ context.Context, email string) (StoredUser, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	id, ok := r.byEmail[email]
	if !ok {
		return StoredUser{}, false, nil
	}
	rec, exists := r.byID[id]
	return rec, exists, nil
}

func (r *fileUserRepo) FindByID(_ context.Context, id string) (StoredUser, bool, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	rec, ok := r.byID[id]
	return rec, ok, nil
}

func (r *fileUserRepo) BumpTokenVersion(_ context.Context, userID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.byID[userID]
	if !ok {
		return ErrUserNotFound
	}
	if rec.TokenVersion <= 0 {
		rec.TokenVersion = 1
	}
	rec.TokenVersion++
	r.byID[userID] = rec
	if r.dataPath != "" {
		return r.saveLocked()
	}
	return nil
}

func (r *fileUserRepo) Delete(_ context.Context, userID string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.byID[userID]
	if !ok {
		return ErrUserNotFound
	}
	delete(r.byID, userID)
	delete(r.byEmail, rec.Email)
	for tokHash, resetRec := range r.resets {
		if resetRec.UserID == userID {
			delete(r.resets, tokHash)
		}
	}
	if r.dataPath != "" {
		return r.saveLocked()
	}
	return nil
}

func (r *fileUserRepo) CreatePasswordReset(_ context.Context, userID, tokenHash string, expiresAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.byID[userID]; !ok {
		return ErrUserNotFound
	}
	now := time.Now().UTC()
	for hash, rec := range r.resets {
		if rec.UserID == userID && rec.UsedAt == nil {
			delete(r.resets, hash)
		} else if rec.ExpiresAt.Add(24 * time.Hour).Before(now) {
			delete(r.resets, hash)
		}
	}
	r.resets[tokenHash] = passwordResetRecord{
		UserID:    userID,
		TokenHash: tokenHash,
		ExpiresAt: expiresAt.UTC(),
	}
	if r.dataPath != "" {
		return r.saveLocked()
	}
	return nil
}

func (r *fileUserRepo) ConsumePasswordReset(_ context.Context, tokenHash, newPasswordHash string, now time.Time) (string, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec, ok := r.resets[tokenHash]
	if !ok || rec.UsedAt != nil || !rec.ExpiresAt.After(now.UTC()) {
		return "", false, nil
	}
	userRec, exists := r.byID[rec.UserID]
	if !exists {
		return "", false, nil
	}
	if userRec.TokenVersion <= 0 {
		userRec.TokenVersion = 1
	}
	userRec.PasswordHash = newPasswordHash
	userRec.TokenVersion++
	r.byID[rec.UserID] = userRec

	usedAt := now.UTC()
	for h, resetRec := range r.resets {
		if resetRec.UserID == rec.UserID && resetRec.UsedAt == nil {
			resetRec.UsedAt = &usedAt
			r.resets[h] = resetRec
		}
	}
	if r.dataPath != "" {
		if err := r.saveLocked(); err != nil {
			return "", false, err
		}
	}
	return rec.UserID, true, nil
}

func (r *fileUserRepo) loadLocked() error {
	raw, err := os.ReadFile(r.dataPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read auth store %s: %w", r.dataPath, err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return nil
	}
	var file persistedUsersFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return fmt.Errorf("parse auth store %s: %w", r.dataPath, err)
	}
	for _, rec := range file.Users {
		if rec.ID == "" || rec.Email == "" {
			continue
		}
		if rec.TokenVersion <= 0 {
			rec.TokenVersion = 1
		}
		r.byID[rec.ID] = rec
		r.byEmail[rec.Email] = rec.ID
	}
	for _, resetRec := range file.PasswordResets {
		if resetRec.TokenHash == "" || resetRec.UserID == "" {
			continue
		}
		r.resets[resetRec.TokenHash] = resetRec
	}
	return nil
}

func (r *fileUserRepo) saveLocked() error {
	dir := filepath.Dir(r.dataPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create auth dir: %w", err)
	}
	users := make([]StoredUser, 0, len(r.byID))
	for _, u := range r.byID {
		users = append(users, u)
	}
	resets := make([]passwordResetRecord, 0, len(r.resets))
	for _, rr := range r.resets {
		resets = append(resets, rr)
	}
	raw, err := json.MarshalIndent(persistedUsersFile{Users: users, PasswordResets: resets}, "", "  ")
	if err != nil {
		return fmt.Errorf("encode auth store: %w", err)
	}
	tmp, err := os.CreateTemp(dir, ".users-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp auth file: %w", err)
	}
	tmpName := tmp.Name()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("chmod temp auth file: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("write temp auth file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close temp auth file: %w", err)
	}
	if err := os.Rename(tmpName, r.dataPath); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename auth store: %w", err)
	}
	return nil
}
