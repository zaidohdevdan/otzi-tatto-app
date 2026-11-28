package auth

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	pbkdf2Iterations = 600_000
	pbkdf2SaltBytes  = 16
	pbkdf2KeyBytes   = 32
	tokenTTL         = 24 * time.Hour
	passwordResetTTL = 30 * time.Minute
	hashScheme       = "pbkdf2_sha256"
)

var (
	ErrInvalidInput       = errors.New("dados inválidos")
	ErrEmailTaken         = errors.New("este e-mail já está cadastrado")
	ErrInvalidCredentials = errors.New("e-mail ou senha incorretos")
	ErrInvalidToken       = errors.New("sessão inválida ou expirada")
	ErrInvalidResetToken  = errors.New("link de recuperação inválido ou expirado")
	ErrUserNotFound       = errors.New("usuário não encontrado")
)

// dummyHash ensures VerifyPassword runs full PBKDF2 work even when an account does not exist.
const dummyHash = "pbkdf2_sha256$600000$000102030405060708090a0b0c0d0e0f$000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

// User represents a public authenticated account (never contains secrets/hashes).
type User struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

// StoredUser includes the password hash and token revocation version for persistence adapters.
type StoredUser struct {
	User
	PasswordHash string `json:"password_hash"`
	TokenVersion int    `json:"token_version,omitempty"`
}

// UserRepository defines the persistence contract for user accounts.
type UserRepository interface {
	Create(ctx context.Context, user StoredUser) error
	FindByEmail(ctx context.Context, email string) (StoredUser, bool, error)
	FindByID(ctx context.Context, id string) (StoredUser, bool, error)
	BumpTokenVersion(ctx context.Context, userID string) error
	Delete(ctx context.Context, userID string) error
	CreatePasswordReset(ctx context.Context, userID, tokenHash string, expiresAt time.Time) error
	ConsumePasswordReset(ctx context.Context, tokenHash, newPasswordHash string, now time.Time) (userID string, ok bool, err error)
}

// Claims represents validated HS256 JWT session claims.
type Claims struct {
	Sub          string `json:"sub"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	TokenVersion int    `json:"ver,omitempty"`
	IssuedAt     int64  `json:"iat"`
	ExpiresAt    int64  `json:"exp"`
}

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

// Service manages user registration, credential verification, and HS256 JWT sessions.
type Service struct {
	repo   UserRepository
	secret []byte
	nowFn  func() time.Time
}

// NewService creates an authentication service backed by optional local JSON persistence.
// If jwtSecret is empty, a cryptographically random 32-byte key is generated for this process.
func NewService(dataPath string, jwtSecret []byte) (*Service, error) {
	repo, err := newFileUserRepo(dataPath)
	if err != nil {
		return nil, err
	}
	return NewServiceWithRepo(repo, jwtSecret)
}

// NewServiceWithRepo creates an authentication service using a custom UserRepository.
func NewServiceWithRepo(repo UserRepository, jwtSecret []byte) (*Service, error) {
	if repo == nil {
		return nil, errors.New("auth repository is required")
	}
	secret := make([]byte, len(jwtSecret))
	copy(secret, jwtSecret)
	if len(secret) == 0 {
		secret = make([]byte, 32)
		if _, err := rand.Read(secret); err != nil {
			return nil, fmt.Errorf("generate ephemeral jwt secret: %w", err)
		}
		log.Printf("[AUTH] OTZI_JWT_SECRET não definido — usando segredo efêmero (sessões expiram ao reiniciar o servidor)")
	}
	return &Service{
		repo:   repo,
		secret: secret,
		nowFn:  time.Now,
	}, nil
}

// HashPassword hashes password with a 16-byte random salt using PBKDF2-SHA256.
func HashPassword(password string) (string, error) {
	if len(password) < 8 || len(password) > 128 {
		return "", ErrInvalidInput
	}
	salt := make([]byte, pbkdf2SaltBytes)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("generate salt: %w", err)
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, pbkdf2Iterations, pbkdf2KeyBytes)
	if err != nil {
		return "", fmt.Errorf("pbkdf2 derive: %w", err)
	}
	return fmt.Sprintf("%s$%d$%s$%s",
		hashScheme,
		pbkdf2Iterations,
		hex.EncodeToString(salt),
		hex.EncodeToString(dk),
	), nil
}

// VerifyPassword checks password against an encoded PBKDF2-SHA256 hash in constant time.
func VerifyPassword(encoded, password string) bool {
	parts := strings.Split(encoded, "$")
	if len(parts) != 4 || parts[0] != hashScheme {
		return false
	}
	iters, err := strconv.Atoi(parts[1])
	if err != nil || iters < 10_000 {
		return false
	}
	salt, err := hex.DecodeString(parts[2])
	if err != nil || len(salt) == 0 {
		return false
	}
	expected, err := hex.DecodeString(parts[3])
	if err != nil || len(expected) == 0 {
		return false
	}
	derived, err := pbkdf2.Key(sha256.New, password, salt, iters, len(expected))
	if err != nil {
		return false
	}
	return subtle.ConstantTimeCompare(derived, expected) == 1
}

// Register creates a new user account, persists it, and issues a signed JWT.
func (s *Service) Register(name, email, password string) (User, string, error) {
	return s.RegisterContext(context.Background(), name, email, password)
}

// RegisterContext creates a new user account respecting ctx cancellation.
func (s *Service) RegisterContext(ctx context.Context, name, email, password string) (User, string, error) {
	cleanName := strings.TrimSpace(name)
	cleanEmail, ok := normalizeAndValidateEmail(email)
	if !ok {
		return User{}, "", fmt.Errorf("%w: informe um e-mail válido", ErrInvalidInput)
	}
	nameLen := utf8.RuneCountInString(cleanName)
	if nameLen < 2 || nameLen > 80 {
		return User{}, "", fmt.Errorf("%w: informe seu nome (2 a 80 caracteres)", ErrInvalidInput)
	}
	if len(password) < 8 || len(password) > 128 {
		return User{}, "", fmt.Errorf("%w: a senha deve ter entre 8 e 128 caracteres", ErrInvalidInput)
	}

	hash, err := HashPassword(password)
	if err != nil {
		return User{}, "", err
	}

	userID, err := newUserID()
	if err != nil {
		return User{}, "", err
	}

	rec := StoredUser{
		User: User{
			ID:        userID,
			Name:      cleanName,
			Email:     cleanEmail,
			CreatedAt: s.nowFn().UTC(),
		},
		PasswordHash: hash,
		TokenVersion: 1,
	}

	if err := s.repo.Create(ctx, rec); err != nil {
		return User{}, "", err
	}

	token, err := s.issueToken(rec)
	if err != nil {
		return User{}, "", err
	}
	return rec.User, token, nil
}

// Login authenticates an existing account and issues a fresh signed JWT.
func (s *Service) Login(email, password string) (User, string, error) {
	return s.LoginContext(context.Background(), email, password)
}

// LoginContext authenticates an existing account respecting ctx cancellation.
func (s *Service) LoginContext(ctx context.Context, email, password string) (User, string, error) {
	cleanEmail, ok := normalizeAndValidateEmail(email)
	if !ok || len(password) == 0 || len(password) > 128 {
		_ = VerifyPassword(dummyHash, "timing-pad")
		return User{}, "", ErrInvalidCredentials
	}

	rec, exists, err := s.repo.FindByEmail(ctx, cleanEmail)
	if err != nil {
		return User{}, "", err
	}
	if !exists {
		_ = VerifyPassword(dummyHash, password)
		return User{}, "", ErrInvalidCredentials
	}
	if !VerifyPassword(rec.PasswordHash, password) {
		return User{}, "", ErrInvalidCredentials
	}

	token, err := s.issueToken(rec)
	if err != nil {
		return User{}, "", err
	}
	return rec.User, token, nil
}

// VerifyToken validates an HS256 JWT signature and expiration timestamp.
func (s *Service) VerifyToken(token string) (Claims, error) {
	parts := strings.Split(strings.TrimSpace(token), ".")
	if len(parts) != 3 {
		return Claims{}, ErrInvalidToken
	}

	headerBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var hdr struct {
		Alg string `json:"alg"`
		Typ string `json:"typ"`
	}
	if err := json.Unmarshal(headerBytes, &hdr); err != nil || hdr.Alg != "HS256" || hdr.Typ != "JWT" {
		return Claims{}, ErrInvalidToken
	}

	signingInput := parts[0] + "." + parts[1]
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	mac := hmac.New(sha256.New, s.secret)
	_, _ = mac.Write([]byte(signingInput))
	expectedSig := mac.Sum(nil)
	if !hmac.Equal(sig, expectedSig) {
		return Claims{}, ErrInvalidToken
	}

	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return Claims{}, ErrInvalidToken
	}
	var claims Claims
	if err := json.Unmarshal(payloadBytes, &claims); err != nil {
		return Claims{}, ErrInvalidToken
	}
	if claims.Sub == "" || claims.ExpiresAt <= s.nowFn().Unix() {
		return Claims{}, ErrInvalidToken
	}
	return claims, nil
}

// VerifyActiveUser validates the JWT signature, expiry, user existence, and non-revoked token_version.
func (s *Service) VerifyActiveUser(token string) (User, error) {
	claims, err := s.VerifyToken(token)
	if err != nil {
		return User{}, err
	}
	rec, ok, err := s.repo.FindByID(context.Background(), claims.Sub)
	if err != nil || !ok {
		return User{}, ErrInvalidToken
	}
	activeVer := rec.TokenVersion
	if activeVer <= 0 {
		activeVer = 1
	}
	if claims.TokenVersion == 0 {
		if activeVer != 1 {
			return User{}, ErrInvalidToken
		}
	} else if claims.TokenVersion != activeVer {
		return User{}, ErrInvalidToken
	}
	return rec.User, nil
}

// Logout invalidates all previously issued JWTs for userID by bumping token_version.
func (s *Service) Logout(userID string) error {
	return s.repo.BumpTokenVersion(context.Background(), userID)
}

// DeleteAccount permanently removes userID from the identity repository.
func (s *Service) DeleteAccount(userID string) error {
	return s.repo.Delete(context.Background(), userID)
}

// GetUser looks up a registered user by ID.
func (s *Service) GetUser(id string) (User, bool) {
	rec, ok, err := s.repo.FindByID(context.Background(), id)
	if err != nil || !ok {
		return User{}, false
	}
	return rec.User, true
}

// RefreshSession issues a rotated short-lived JWT for an existing active user.
func (s *Service) RefreshSession(userID string) (User, string, error) {
	rec, ok, err := s.repo.FindByID(context.Background(), userID)
	if err != nil || !ok {
		return User{}, "", ErrInvalidToken
	}
	token, err := s.issueToken(rec)
	if err != nil {
		return User{}, "", err
	}
	return rec.User, token, nil
}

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

func (s *Service) issueToken(rec StoredUser) (string, error) {
	now := s.nowFn().UTC()
	ver := rec.TokenVersion
	if ver <= 0 {
		ver = 1
	}
	claims := Claims{
		Sub:          rec.ID,
		Email:        rec.Email,
		Name:         rec.Name,
		TokenVersion: ver,
		IssuedAt:     now.Unix(),
		ExpiresAt:    now.Add(tokenTTL).Unix(),
	}
	hdrJSON := `{"alg":"HS256","typ":"JWT"}`
	payloadJSON, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	encHdr := base64.RawURLEncoding.EncodeToString([]byte(hdrJSON))
	encPayload := base64.RawURLEncoding.EncodeToString(payloadJSON)
	signingInput := encHdr + "." + encPayload

	mac := hmac.New(sha256.New, s.secret)
	_, _ = mac.Write([]byte(signingInput))
	encSig := base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	return signingInput + "." + encSig, nil
}

func newUserID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate user id: %w", err)
	}
	return "usr_" + hex.EncodeToString(b[:]), nil
}

func normalizeAndValidateEmail(raw string) (string, bool) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if len(email) < 5 || len(email) > 120 || strings.ContainsAny(email, " \t\r\n") {
		return "", false
	}
	if strings.Count(email, "@") != 1 {
		return "", false
	}
	local, domain, _ := strings.Cut(email, "@")
	if len(local) == 0 || len(domain) < 3 || !strings.Contains(domain, ".") {
		return "", false
	}
	if strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return "", false
	}
	return email, true
}
