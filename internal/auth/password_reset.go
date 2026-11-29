package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
)

// RequestPasswordReset generates a short-lived password reset token when email matches a registered account.
// If no account matches, it returns found=false and err=nil so callers can respond uniformly.
func (s *Service) RequestPasswordReset(email string) (User, string, bool, error) {
	return s.RequestPasswordResetContext(context.Background(), email)
}

// RequestPasswordResetContext respects ctx cancellation while issuing a password reset token.
func (s *Service) RequestPasswordResetContext(ctx context.Context, email string) (User, string, bool, error) {
	cleanEmail, ok := normalizeAndValidateEmail(email)
	if !ok {
		return User{}, "", false, fmt.Errorf("%w: informe um e-mail válido", ErrInvalidInput)
	}
	rec, exists, err := s.repo.FindByEmail(ctx, cleanEmail)
	if err != nil {
		return User{}, "", false, err
	}
	if !exists {
		return User{}, "", false, nil
	}
	var rawBytes [32]byte
	if _, err := rand.Read(rawBytes[:]); err != nil {
		return User{}, "", false, fmt.Errorf("generate reset token: %w", err)
	}
	rawToken := base64.RawURLEncoding.EncodeToString(rawBytes[:])
	tokenHash := hashResetToken(rawToken)
	expiresAt := s.nowFn().UTC().Add(passwordResetTTL)
	if err := s.repo.CreatePasswordReset(ctx, rec.ID, tokenHash, expiresAt); err != nil {
		return User{}, "", false, err
	}
	return rec.User, rawToken, true, nil
}

// ResetPassword validates the single-use reset token, updates the password hash,
// and bumps token_version to revoke all active sessions.
func (s *Service) ResetPassword(rawToken, newPassword string) (string, error) {
	return s.ResetPasswordContext(context.Background(), rawToken, newPassword)
}

// ResetPasswordContext respects ctx cancellation while consuming a password reset token.
func (s *Service) ResetPasswordContext(ctx context.Context, rawToken, newPassword string) (string, error) {
	cleanToken := strings.TrimSpace(rawToken)
	if len(cleanToken) < 20 || len(cleanToken) > 256 {
		return "", ErrInvalidResetToken
	}
	if len(newPassword) < 8 || len(newPassword) > 128 {
		return "", fmt.Errorf("%w: a nova senha deve ter entre 8 e 128 caracteres", ErrInvalidInput)
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return "", err
	}
	userID, ok, err := s.repo.ConsumePasswordReset(ctx, hashResetToken(cleanToken), hash, s.nowFn().UTC())
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrInvalidResetToken
	}
	return userID, nil
}

func hashResetToken(rawToken string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawToken)))
	return hex.EncodeToString(sum[:])
}
