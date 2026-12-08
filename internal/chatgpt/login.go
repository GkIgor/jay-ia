package chatgpt

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

const callbackPath = "/auth/callback"

type LoginOptions struct {
	Account string
	New     bool
	Consent bool
}

type authorization struct {
	code, clientID, verifier, redirect, nonce string
	err                                       error
}

// Login only publishes a short-lived loopback link. OAuth values stay in the
// browser redirect and never appear in CLI output or a process argument.
func (m *Manager) Login(ctx context.Context, options LoginOptions, showLink func(string) error) (AccountInfo, error) {
	var host string
	var selected account
	err := m.store.locked(ctx, func(s *state) error {
		if !options.New {
			id := options.Account
			if id == "" {
				id = s.Active
			}
			if id != "" {
				var ok bool
				selected, ok = s.Accounts[id]
				if !ok {
					return errors.New("unknown Jay ChatGPT registration")
				}
			}
		}
		if s.HostID == "" {
			if err := ensureHostID(s); err != nil {
				return err
			}
			if err := m.store.save(s); err != nil {
				return err
			}
		}
		host = s.HostID
		return nil
	})
	if err != nil {
		return AccountInfo{}, err
	}

	for attempt := 0; ; attempt++ {
		auth, err := m.waitForAuthorization(ctx, host, selected, options.Consent, showLink)
		if err != nil {
			return AccountInfo{}, err
		}
		info, err := m.completeLogin(ctx, selected, auth)
		var failure *oauthFailure
		if attempt == 0 && errors.As(err, &failure) && failure.code == "invalid_grant" {
			selected.ClientID = auth.clientID
			continue
		}
		return info, err
	}
}

func (m *Manager) completeLogin(ctx context.Context, selected account, auth authorization) (AccountInfo, error) {
	var info AccountInfo
	err := m.store.locked(ctx, func(s *state) error {
		result, err := m.exchange(ctx, url.Values{
			"grant_type": {"authorization_code"}, "client_id": {auth.clientID}, "code": {auth.code},
			"code_verifier": {auth.verifier}, "redirect_uri": {auth.redirect},
		})
		if err != nil {
			return err
		}
		claims, err := m.verifyIdentity(ctx, result.ID, auth.clientID, auth.nonce)
		if err != nil {
			return err
		}
		previous := s.Accounts[auth.clientID]
		if (selected.Subject != "" && selected.Subject != claims.Subject) ||
			(previous.Subject != "" && previous.Subject != claims.Subject) {
			return errors.New("ChatGPT account does not match the selected registration")
		}
		a := account{ClientID: auth.clientID, Subject: claims.Subject, Email: claims.Email, IDToken: result.ID}
		if err := a.applyTokens(result, m.now()); err != nil {
			return err
		}
		s.Accounts[a.ClientID] = a
		s.Active = a.ClientID
		if err := m.store.save(s); err != nil {
			return err
		}
		info = accountInfo(a, true)
		return nil
	})
	return info, err
}

func randomChallenge() (string, error) {
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", errors.New("could not generate ChatGPT authorization challenge")
	}
	return base64.RawURLEncoding.EncodeToString(raw[:]), nil
}

func (m *Manager) waitForAuthorization(ctx context.Context, host string, selected account, consent bool, showLink func(string) error) (authorization, error) {
	stateValue, err := randomChallenge()
	if err != nil {
		return authorization{}, err
	}
	nonce, err := randomChallenge()
	if err != nil {
		return authorization{}, err
	}
	verifier, err := randomChallenge()
	if err != nil {
		return authorization{}, err
	}
	relay, err := randomChallenge()
	if err != nil {
		return authorization{}, err
	}
	listener, err := (&net.ListenConfig{}).Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return authorization{}, errors.New("could not listen for the ChatGPT loopback callback")
	}
	defer listener.Close()
	authority := listener.Addr().String()
	local := "http://" + authority
	redirect := local + callbackPath
	target, err := url.Parse(m.urls.authorize)
	if err != nil {
		return authorization{}, errors.New("invalid ChatGPT authorization endpoint")
	}
	challenge := sha256.Sum256([]byte(verifier))
	params := url.Values{
		"client_id": {selected.ClientID}, "ext_agent_host_id": {host}, "response_type": {"code"},
		"redirect_uri": {redirect}, "resource": {resource}, "scope": {requestedScope},
		"state": {stateValue}, "nonce": {nonce}, "code_challenge_method": {"S256"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])},
	}
	if selected.ClientID == "" {
		params.Set("client_id", registrationClient)
		params.Set("agent_name_hint", "Jay")
	} else if selected.IDToken != "" {
		params.Set("id_token_hint", selected.IDToken)
	}
	if consent {
		params.Set("prompt", "consent")
	}
	target.RawQuery = params.Encode()

	relayPath := "/start/" + relay
	var started, consumed atomic.Bool
	callback := make(chan authorization, 1)
	server := &http.Server{
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second,
		MaxHeaderBytes: 16 << 10,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("Referrer-Policy", "no-referrer")
			w.Header().Set("Content-Security-Policy", "default-src 'none'")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			if r.Host != authority || r.Method != http.MethodGet {
				http.Error(w, "Invalid ChatGPT callback request.", http.StatusBadRequest)
				return
			}
			switch r.URL.Path {
			case relayPath:
				if !started.CompareAndSwap(false, true) {
					http.Error(w, "This sign-in link was already used.", http.StatusGone)
					return
				}
				w.Header().Set("Location", target.String())
				w.WriteHeader(http.StatusSeeOther)
			case callbackPath:
				values, err := url.ParseQuery(r.URL.RawQuery)
				if err != nil || len(values["state"]) != 1 ||
					subtle.ConstantTimeCompare([]byte(values.Get("state")), []byte(stateValue)) != 1 {
					http.Error(w, "Invalid ChatGPT authorization state.", http.StatusBadRequest)
					return
				}
				if !consumed.CompareAndSwap(false, true) {
					http.Error(w, "This callback was already used.", http.StatusGone)
					return
				}
				result := callbackGrant(values, selected.ClientID)
				result.verifier, result.redirect, result.nonce = verifier, redirect, nonce
				if result.err != nil {
					http.Error(w, "ChatGPT sign-in did not complete. Return to Jay.", http.StatusBadRequest)
				} else {
					_, _ = io.WriteString(w, "ChatGPT authorization received. Return to Jay to finish signing in.")
				}
				callback <- result
			default:
				http.NotFound(w, r)
			}
		}),
	}
	defer server.Close()
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	if err := showLink(local + relayPath); err != nil {
		return authorization{}, err
	}
	select {
	case result := <-callback:
		return result, result.err
	case <-serveErr:
		return authorization{}, errors.New("ChatGPT callback server stopped unexpectedly")
	case <-ctx.Done():
		return authorization{}, ctx.Err()
	}
}

func validIssuedClient(id string) bool {
	if id == "" || id == registrationClient || len(id) > 256 {
		return false
	}
	return strings.IndexFunc(id, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.')
	}) == -1
}

func callbackGrant(values url.Values, selected string) authorization {
	if values.Has("error") {
		return authorization{err: errors.New("ChatGPT authorization was declined or failed")}
	}
	id := values.Get("client_id")
	if id == "" {
		id = selected
	}
	code := values.Get("code")
	if len(values["client_id"]) > 1 || len(values["code"]) != 1 || code == "" ||
		!validIssuedClient(id) || (selected != "" && selected != id) {
		return authorization{err: errors.New("ChatGPT callback did not return the expected authorization code and issued client ID")}
	}
	return authorization{code: code, clientID: id}
}
