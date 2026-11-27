package auth

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRegisterLoginVerifyAndPersistence(t *testing.T) {
	dataPath := filepath.Join(t.TempDir(), "users.json")
	secret := []byte("0123456789abcdef0123456789abcdef")

	svc, err := NewService(dataPath, secret)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	user, token, err := svc.Register("Maria Ink", "Maria@Studio.COM", "segredo123")
	if err != nil {
		t.Fatalf("Register failed: %v", err)
	}
	if user.Email != "maria@studio.com" || user.Name != "Maria Ink" || user.ID == "" {
		t.Fatalf("unexpected registered user: %+v", user)
	}

	claims, err := svc.VerifyToken(token)
	if err != nil {
		t.Fatalf("VerifyToken failed: %v", err)
	}
	if claims.Sub != user.ID || claims.Email != user.Email {
		t.Fatalf("unexpected claims: %+v", claims)
	}

	// Duplicate registration fails cleanly.
	if _, _, err := svc.Register("Outra", "maria@studio.com", "segredo123"); !errors.Is(err, ErrEmailTaken) {
		t.Fatalf("expected ErrEmailTaken, got %v", err)
	}

	// Wrong password fails with ErrInvalidCredentials.
	if _, _, err := svc.Login("maria@studio.com", "errada123"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}

	// Reload service from disk and verify Login works across restarts.
	reloaded, err := NewService(dataPath, secret)
	if err != nil {
		t.Fatalf("reload NewService failed: %v", err)
	}
	loggedUser, freshToken, err := reloaded.Login("MARIA@studio.com", "segredo123")
	if err != nil {
		t.Fatalf("reloaded Login failed: %v", err)
	}
	if loggedUser.ID != user.ID || freshToken == "" {
		t.Fatalf("unexpected reloaded login result: %+v", loggedUser)
	}
}

func TestValidationAndTokenSecurity(t *testing.T) {
	svc, err := NewService("", []byte("super-secret-key-for-testing-only-32"))
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}

	if _, _, err := svc.Register("A", "bad-email", "12345678"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for bad email, got %v", err)
	}
	if _, _, err := svc.Register("Ana", "ana@tattoo.com", "123"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for short password, got %v", err)
	}

	now := time.Date(2026, 11, 24, 16, 0, 0, 0, time.UTC)
	svc.nowFn = func() time.Time { return now }

	_, token, err := svc.Register("Ana", "ana@tattoo.com", "senhaForte123")
	if err != nil {
		t.Fatalf("Register failed: %v", err)
	}

	// Tampered signature must fail.
	tampered := token[:len(token)-2] + "aa"
	if _, err := svc.VerifyToken(tampered); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken for tampered token, got %v", err)
	}

	// Expired token must fail.
	svc.nowFn = func() time.Time { return now.Add(31 * 24 * time.Hour) }
	if _, err := svc.VerifyToken(token); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected ErrInvalidToken after expiry, got %v", err)
	}
}

func TestLogoutRevokesTokenAndDeleteAccountRemovesUser(t *testing.T) {
	dataPath := filepath.Join(t.TempDir(), "users_rev.json")
	secret := []byte("0123456789abcdef0123456789abcdef")

	svc, err := NewService(dataPath, secret)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	user, tok1, err := svc.Register("Carlos", "carlos@otzi.test", "senha1234")
	if err != nil {
		t.Fatalf("Register: %v", err)
	}
	if u, err := svc.VerifyActiveUser(tok1); err != nil || u.ID != user.ID {
		t.Fatalf("expected VerifyActiveUser to succeed before logout, got u=%+v err=%v", u, err)
	}

	if err := svc.Logout(user.ID); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := svc.VerifyActiveUser(tok1); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected revoked token to fail VerifyActiveUser, got %v", err)
	}

	_, tok2, err := svc.Login("carlos@otzi.test", "senha1234")
	if err != nil {
		t.Fatalf("Login after logout: %v", err)
	}
	if u, err := svc.VerifyActiveUser(tok2); err != nil || u.ID != user.ID {
		t.Fatalf("expected fresh token after re-login to succeed, got %v", err)
	}

	if err := svc.DeleteAccount(user.ID); err != nil {
		t.Fatalf("DeleteAccount: %v", err)
	}
	if _, err := svc.VerifyActiveUser(tok2); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expected deleted user's token to fail, got %v", err)
	}
	if _, _, err := svc.Login("carlos@otzi.test", "senha1234"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected deleted user login to fail, got %v", err)
	}
}
