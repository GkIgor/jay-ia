package chatgpt

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

var (
	ErrSignInRequired    = errors.New("ChatGPT sign-in required; run jay chatgpt login")
	ErrPlanDisabled      = errors.New("ChatGPT plan use is disabled; run jay chatgpt login --consent")
	ErrRevokeUnconfirmed = errors.New("signed out locally; remote revocation was not confirmed; disconnect Jay in ChatGPT Settings")
)

type Manager struct {
	store fileStore
	urls  endpoints
	http  *http.Client
	now   func() time.Time
}

func NewManager() (*Manager, error) {
	config, err := os.UserConfigDir()
	if err != nil || !filepath.IsAbs(config) {
		return nil, errors.New("a local configuration directory is required for Jay ChatGPT credentials")
	}
	return &Manager{
		store: fileStore{dir: filepath.Join(config, "jay", "chatgpt")},
		urls:  openAI,
		http: &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}},
		now: time.Now,
	}, nil
}

type AccountInfo struct {
	ClientID    string
	Email       string
	Active      bool
	SignedIn    bool
	PlanEnabled bool
}

func accountInfo(a account, active bool) AccountInfo {
	return AccountInfo{ClientID: a.ClientID, Email: a.Email, Active: active,
		SignedIn: a.IDToken != "", PlanEnabled: a.hasPlan() && a.Access != ""}
}

func (a account) hasPlan() bool {
	scopes := strings.Fields(a.Scope)
	return slices.Contains(scopes, planScope) && slices.Contains(scopes, invokeScope)
}

func (m *Manager) Accounts(ctx context.Context) ([]AccountInfo, error) {
	var accounts []AccountInfo
	err := m.store.locked(ctx, func(s *state) error {
		for id, a := range s.Accounts {
			accounts = append(accounts, accountInfo(a, id == s.Active))
		}
		return nil
	})
	slices.SortFunc(accounts, func(a, b AccountInfo) int { return strings.Compare(a.ClientID, b.ClientID) })
	return accounts, err
}

func (m *Manager) Select(ctx context.Context, id string) error {
	return m.store.locked(ctx, func(s *state) error {
		if _, ok := s.Accounts[id]; !ok {
			return errors.New("unknown Jay ChatGPT registration")
		}
		s.Active = id
		return m.store.save(s)
	})
}

func (m *Manager) Logout(ctx context.Context, id string) error {
	return m.store.locked(ctx, func(s *state) error {
		if id == "" {
			id = s.Active
		}
		a, ok := s.Accounts[id]
		if !ok {
			return ErrSignInRequired
		}
		revocation := m.revoke(ctx, a)
		a.clearTokens()
		s.Accounts[id] = a
		if err := m.store.save(s); err != nil {
			return err
		}
		if revocation != nil {
			return ErrRevokeUnconfirmed
		}
		return nil
	})
}

func (a *account) clearTokens() {
	a.IDToken, a.Access, a.Refresh, a.Scope = "", "", "", ""
	a.Expires, a.RefreshAt = time.Time{}, time.Time{}
}

func (m *Manager) AccessToken(ctx context.Context) (string, error) {
	var access string
	err := m.store.locked(ctx, func(s *state) error {
		a, ok := s.Accounts[s.Active]
		if !ok || a.Access == "" {
			return ErrSignInRequired
		}
		if !a.hasPlan() {
			return ErrPlanDisabled
		}
		now := m.now()
		if now.Add(time.Minute).Before(a.Expires) ||
			(now.Before(a.Expires) && (a.Refresh == "" || now.Before(a.RefreshAt))) {
			access = a.Access
			return nil
		}
		if a.Refresh == "" || now.Before(a.RefreshAt) {
			return ErrSignInRequired
		}
		result, err := m.exchange(ctx, map[string][]string{
			"grant_type": {"refresh_token"}, "client_id": {a.ClientID}, "refresh_token": {a.Refresh},
		})
		if err != nil {
			var failed *oauthFailure
			if errors.As(err, &failed) && failed.invalidRefresh() {
				a.clearTokens()
				s.Accounts[s.Active] = a
				return errors.Join(ErrSignInRequired, m.store.save(s))
			}
			return err
		}
		if result.Refresh == "" || result.Refresh == a.Refresh {
			return errors.New("ChatGPT did not return a replacement refresh token")
		}
		if err := a.applyTokens(result, now); err != nil {
			return err
		}
		s.Accounts[s.Active] = a
		if err := m.store.save(s); err != nil {
			return err
		}
		if !a.hasPlan() {
			return ErrPlanDisabled
		}
		access = a.Access
		return nil
	})
	return access, err
}

func (a *account) applyTokens(result tokens, now time.Time) error {
	if result.Access == "" || !strings.EqualFold(result.Type, "Bearer") || result.ExpiresIn <= 0 || result.ExpiresIn > 86400 {
		return errors.New("invalid ChatGPT access-token response")
	}
	a.Access = result.Access
	a.Refresh = result.Refresh
	a.Expires = now.UTC().Add(time.Duration(result.ExpiresIn) * time.Second)
	a.RefreshAt = refreshTime(result.RefreshAt, a.Expires)
	if result.Scope != nil {
		a.Scope = *result.Scope
	}
	return nil
}

func refreshTime(value json.RawMessage, expiry time.Time) time.Time {
	if len(value) == 0 || string(value) == "null" {
		return time.Time{}
	}
	var unixSeconds int64
	if json.Unmarshal(value, &unixSeconds) == nil && unixSeconds > 0 {
		return time.Unix(unixSeconds, 0)
	}
	var timestamp time.Time
	if json.Unmarshal(value, &timestamp) == nil {
		return timestamp
	}
	return expiry
}

func ensureHostID(s *state) error {
	if s.HostID != "" {
		return nil
	}
	id, err := uuid.NewRandom()
	if err != nil {
		return errors.New("cannot create stable Jay ChatGPT host ID")
	}
	s.HostID = "urn:uuid:" + id.String()
	return nil
}
