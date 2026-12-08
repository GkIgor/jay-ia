package chatgpt

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fixtureGrant struct {
	query   url.Values
	subject string
}

func TestLoginRefreshAndLogout(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const issued = "oaiapp_jay_fixture"
	var exchanges, refreshes, revocations atomic.Int32
	var pending sync.Map
	var now atomic.Int64
	now.Store(time.Now().Unix())
	clock := func() time.Time { return time.Unix(now.Load(), 0).UTC() }
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			if r.Method != http.MethodPost || r.ParseForm() != nil ||
				r.Form.Get("client_id") != issued || r.Form.Get("resource") != resource || r.Form.Has("client_secret") {
				t.Error("unexpected OAuth token request")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.Form.Get("grant_type") == "refresh_token" {
				if r.Form.Get("refresh_token") != "refresh-1" || r.Form.Has("scope") {
					t.Error("incorrect token rotation request")
				}
				refreshes.Add(1)
				writeFixtureJSON(w, map[string]any{"access_token": "access-2", "refresh_token": "refresh-2",
					"token_type": "Bearer", "expires_in": 3600, "scope": requestedScope})
				return
			}
			grantValue, ok := pending.LoadAndDelete(r.Form.Get("code"))
			if !ok || r.Form.Get("grant_type") != "authorization_code" {
				t.Error("unexpected grant")
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			grant := grantValue.(fixtureGrant)
			verifier := r.Form.Get("code_verifier")
			challenge := sha256.Sum256([]byte(verifier))
			if grant.query.Get("code_challenge") != base64.RawURLEncoding.EncodeToString(challenge[:]) ||
				r.Form.Get("redirect_uri") != grant.query.Get("redirect_uri") {
				t.Error("PKCE or exact redirect URI was not preserved")
			}
			exchanges.Add(1)
			idToken := makeFixtureID(t, key, issued, grant.subject, grant.query.Get("nonce"), clock())
			writeFixtureJSON(w, map[string]any{"access_token": "access-1", "refresh_token": "refresh-1",
				"token_type": "Bearer", "expires_in": 3600, "scope": requestedScope, "id_token": idToken})
		case "/jwks":
			writeFixtureJSON(w, map[string]any{"keys": []map[string]string{{
				"kid": "key1", "kty": "RSA", "use": "sig", "alg": "RS256",
				"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
				"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
			}}})
		case "/discovery":
			writeFixtureJSON(w, map[string]string{"issuer": issuer, "revocation_endpoint": "http://" + r.Host + "/revoke"})
		case "/revoke":
			if r.Method != http.MethodPost || r.ParseForm() != nil || r.Form.Get("client_id") != issued ||
				r.Form.Get("token") != "refresh-2" || r.Form.Get("token_type_hint") != "refresh_token" {
				t.Error("incorrect revocation request")
			}
			if revocations.Add(1) == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer fixture.Close()

	manager := &Manager{store: fileStore{dir: filepath.Join(t.TempDir(), "credentials")}, now: clock,
		urls: endpoints{fixture.URL + "/authorize", fixture.URL + "/token", fixture.URL + "/jwks", fixture.URL + "/discovery"},
		http: fixture.Client(),
	}
	dir := manager.store.dir
	browser := &http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	var hostID, firstState, firstNonce string
	linkHandler := func(code, subject string, returning bool) func(string) error {
		return func(link string) error {
			location, err := followRelay(t, browser, link)
			if err != nil {
				return err
			}
			query := location.Query()
			if !strings.HasPrefix(location.String(), fixture.URL+"/authorize?") || query.Get("scope") != requestedScope ||
				query.Get("resource") != resource || query.Get("code_challenge_method") != "S256" {
				t.Error("incorrect authorization request")
			}
			if !returning {
				hostID, firstState, firstNonce = query.Get("ext_agent_host_id"), query.Get("state"), query.Get("nonce")
				if hostID == "" || firstState == "" || firstNonce == "" ||
					query.Get("client_id") != registrationClient || query.Get("agent_name_hint") != "Jay" || query.Has("id_token_hint") {
					t.Error("incorrect first registration parameters")
				}
				sendCallback(t, browser, query.Get("redirect_uri"), url.Values{"state": {"wrong"}, "code": {"wrong"}}, http.StatusBadRequest)
			} else if query.Get("client_id") != issued || query.Has("agent_name_hint") || !query.Has("id_token_hint") ||
				query.Get("ext_agent_host_id") != hostID || query.Get("state") == firstState || query.Get("nonce") == firstNonce {
				t.Error("reauthorization did not preserve registration and rotate the challenges")
			}
			callback := url.Values{"code": {code}, "state": {query.Get("state")}}
			if !returning {
				callback.Set("client_id", issued)
			}
			pending.Store(code, fixtureGrant{query: query, subject: subject})
			sendCallback(t, browser, query.Get("redirect_uri"), callback, http.StatusOK)
			return nil
		}
	}

	info, err := manager.Login(t.Context(), LoginOptions{}, linkHandler("first", "local-subject", false))
	if err != nil || info.ClientID != issued || !info.Active || !info.PlanEnabled {
		t.Fatalf("initial registration failed: %+v, %v", info, err)
	}
	if _, err := manager.Login(t.Context(), LoginOptions{}, linkHandler("wrong-identity", "another-subject", true)); err == nil {
		t.Fatal("accepted a different identity for the issued registration")
	}
	info, err = manager.Login(t.Context(), LoginOptions{}, linkHandler("returning", "local-subject", true))
	if err != nil || !info.PlanEnabled || exchanges.Load() != 3 {
		t.Fatalf("returning sign-in failed: %+v, %v", info, err)
	}
	badIdentities := []struct {
		token string
		nonce string
	}{
		{makeFixtureID(t, key, issued, "local-subject", "fixture-nonce", clock()), "different-nonce"},
		{makeFixtureID(t, key, "different-client", "local-subject", "fixture-nonce", clock()), "fixture-nonce"},
		{makeFixtureID(t, key, issued, "local-subject", "fixture-nonce", clock().Add(-2*time.Hour)), "fixture-nonce"},
	}
	valid := makeFixtureID(t, key, issued, "local-subject", "fixture-nonce", clock())
	lastDot := strings.LastIndexByte(valid, '.')
	badIdentities = append(badIdentities, struct {
		token string
		nonce string
	}{valid[:lastDot+1] + "c2lnbmF0dXJl", "fixture-nonce"})
	for _, fixture := range badIdentities {
		if _, err := manager.verifyIdentity(t.Context(), fixture.token, issued, fixture.nonce); err == nil {
			t.Fatal("an invalid ChatGPT ID token passed verification")
		}
	}
	stateFile := filepath.Join(dir, "session.json")
	st, err := os.Stat(stateFile)
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("credential file mode: %v, %v", st, err)
	}

	now.Add(3600)
	peer := *manager
	var group sync.WaitGroup
	for _, client := range []*Manager{manager, &peer} {
		group.Go(func() {
			access, err := client.AccessToken(t.Context())
			if err != nil || access != "access-2" {
				t.Errorf("could not read refreshed session: %v", err)
			}
		})
	}
	group.Wait()
	if refreshes.Load() != 1 {
		t.Fatalf("expected one serialized refresh, got %d", refreshes.Load())
	}

	if err := manager.Logout(t.Context(), ""); err != nil || revocations.Load() != 2 {
		t.Fatalf("logout or revocation retry failed: %v", err)
	}
	if _, err := manager.AccessToken(t.Context()); !errors.Is(err, ErrSignInRequired) {
		t.Fatalf("signed-out session was reusable: %v", err)
	}
	accounts, err := manager.Accounts(t.Context())
	if err != nil || len(accounts) != 1 || accounts[0].ClientID != issued || accounts[0].SignedIn {
		t.Fatalf("sign-out lost registration mapping or retained credentials: %+v, %v", accounts, err)
	}
	offline, err := manager.store.load()
	if err != nil || offline.HostID != hostID || offline.Accounts[issued].Refresh != "" || offline.Accounts[issued].IDToken != "" {
		t.Fatal("sign-out lost the stable host ID or retained tokens")
	}
	if err := os.Chmod(stateFile, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Accounts(t.Context()); err == nil {
		t.Fatal("accepted a credential file readable by other users")
	}
}

func TestAccessTokenRequiresPlanGrant(t *testing.T) {
	manager := &Manager{store: fileStore{dir: filepath.Join(t.TempDir(), "credentials")}, now: time.Now}
	const id = "oaiapp_scope_fixture"
	err := manager.store.locked(t.Context(), func(snapshot *state) error {
		snapshot.Active = id
		snapshot.Accounts[id] = account{ClientID: id, Access: "identity-only-fixture", Scope: "openid email", Expires: time.Now().Add(time.Hour)}
		return manager.store.save(snapshot)
	})
	if err != nil {
		t.Fatal(err)
	}
	if access, err := manager.AccessToken(t.Context()); access != "" || !errors.Is(err, ErrPlanDisabled) {
		t.Fatal("a login without the plan grant was usable for inference")
	}
}

func TestLoginDeclineDoesNotExchange(t *testing.T) {
	manager := &Manager{store: fileStore{dir: filepath.Join(t.TempDir(), "credentials")}, urls: openAI, now: time.Now}
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	_, err := manager.Login(ctx, LoginOptions{}, func(link string) error {
		location, err := followRelay(t, browser, link)
		if err != nil {
			return err
		}
		query := location.Query()
		sendCallback(t, browser, query.Get("redirect_uri"), url.Values{
			"state": {query.Get("state")}, "error": {"access_denied"},
		}, http.StatusBadRequest)
		return nil
	})
	if err == nil {
		t.Fatal("declined authorization succeeded")
	}
	accounts, err := manager.Accounts(ctx)
	if err != nil || len(accounts) != 0 {
		t.Fatalf("declined authorization created an account: %+v, %v", accounts, err)
	}
}

func TestCallbackRejectsMissingOrChangedClientID(t *testing.T) {
	for _, input := range []struct{ issued, selected string }{
		{"", ""}, {registrationClient, ""}, {"oaiapp_other", "oaiapp_selected"},
	} {
		if result := callbackGrant(url.Values{"code": {"fixture"}, "client_id": {input.issued}}, input.selected); result.err == nil {
			t.Fatal("callback accepted an unexpected client ID")
		}
	}
}

func makeFixtureID(t *testing.T, key *rsa.PrivateKey, client, subject, nonce string, now time.Time) string {
	t.Helper()
	claims, err := json.Marshal(map[string]any{"iss": issuer, "aud": []string{client}, "sub": subject, "nonce": nonce,
		"iat": now.Unix(), "exp": now.Add(time.Hour).Unix(), "email": "fixture@example.invalid"})
	if err != nil {
		t.Error(err)
		return ""
	}
	encoded := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","kid":"key1"}`)) + "." + base64.RawURLEncoding.EncodeToString(claims)
	digest := sha256.Sum256([]byte(encoded))
	signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		t.Error(err)
		return ""
	}
	return encoded + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func followRelay(t *testing.T, browser *http.Client, link string) (*url.URL, error) {
	t.Helper()
	response, err := browser.Get(link)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusSeeOther {
		t.Errorf("loopback link returned HTTP %d", response.StatusCode)
	}
	return response.Location()
}

func sendCallback(t *testing.T, browser *http.Client, uri string, values url.Values, status int) {
	t.Helper()
	response, err := browser.Get(uri + "?" + values.Encode())
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != status {
		t.Fatalf("loopback callback returned HTTP %d, want %d", response.StatusCode, status)
	}
}

func writeFixtureJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}
