package chatgpt

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	issuer             = "https://auth.openai.com"
	resource           = "https://api.openai.com/v1"
	registrationClient = "dynamic_agent_client"
	planScope          = "chatgpt.tokens.use.direct"
	invokeScope        = "resource.invoke"
	requestedScope     = "openid profile email offline_access " + invokeScope + " " + planScope
)

type endpoints struct {
	authorize string
	token     string
	jwks      string
	discovery string
}

var openAI = endpoints{
	authorize: issuer + "/api/accounts/authorize",
	token:     issuer + "/api/accounts/oauth/token",
	jwks:      issuer + "/.well-known/jwks.json",
	discovery: issuer + "/.well-known/openid-configuration",
}

type tokens struct {
	Access    string          `json:"access_token"`
	Refresh   string          `json:"refresh_token"`
	ID        string          `json:"id_token"`
	Type      string          `json:"token_type"`
	ExpiresIn int             `json:"expires_in"`
	Scope     *string         `json:"scope"`
	RefreshAt json.RawMessage `json:"earliest_refresh_at"`
}

type oauthFailure struct {
	status int
	code   string
}

func (e *oauthFailure) Error() string {
	if e.code == "" {
		return fmt.Sprintf("ChatGPT OAuth request failed (HTTP %d)", e.status)
	}
	return fmt.Sprintf("ChatGPT OAuth request failed (HTTP %d, %s)", e.status, e.code)
}

func (e *oauthFailure) invalidRefresh() bool {
	switch e.code {
	case "invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired",
		"refresh_token_invalidated", "refresh_token_reused":
		return true
	default:
		return false
	}
}

func (m *Manager) exchange(ctx context.Context, form url.Values) (tokens, error) {
	var result tokens
	// The same resource value binds the initial grant and its renewals.
	form.Set("resource", resource)
	err := m.request(ctx, m.urls.token, form, &result)
	return result, err
}

func (m *Manager) request(ctx context.Context, endpoint string, form url.Values, output any) error {
	method := http.MethodGet
	var body io.Reader
	if form != nil {
		method = http.MethodPost
		body = strings.NewReader(form.Encode())
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return errors.New("could not construct ChatGPT authorization request")
	}
	if form != nil {
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	request.Header.Set("Accept", "application/json")
	response, err := m.http.Do(request)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errOAuthTransport
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		var failure struct{ Error string }
		_ = json.NewDecoder(io.LimitReader(response.Body, 64<<10)).Decode(&failure)
		switch failure.Error {
		case "invalid_grant", "invalid_client", "invalid_refresh_token", "token_expired", "refresh_token_expired",
			"refresh_token_invalidated", "refresh_token_reused", "access_denied":
		default:
			failure.Error = ""
		}
		return &oauthFailure{status: response.StatusCode, code: failure.Error}
	}
	if output == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 1<<20)).Decode(output); err != nil {
		return errors.New("invalid response from ChatGPT authorization service")
	}
	return nil
}

var errOAuthTransport = errors.New("ChatGPT authorization service is unavailable")

func willRetryRevocation(err error) bool {
	var failure *oauthFailure
	return errors.Is(err, errOAuthTransport) || (errors.As(err, &failure) && failure.status >= 500)
}

func (m *Manager) revoke(ctx context.Context, a account) error {
	if a.Refresh == "" {
		return nil
	}
	for i := 0; ; i++ {
		err := m.revokeOnce(ctx, a)
		if !willRetryRevocation(err) || i == 2 {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(1<<i) * 250 * time.Millisecond):
		}
	}
}

func (m *Manager) revokeOnce(ctx context.Context, a account) error {
	var metadata struct {
		Issuer     string `json:"issuer"`
		Revocation string `json:"revocation_endpoint"`
	}
	if err := m.request(ctx, m.urls.discovery, nil, &metadata); err != nil {
		return err
	}
	authority, err := url.Parse(m.urls.discovery)
	endpoint, endpointErr := url.Parse(metadata.Revocation)
	if err != nil || endpointErr != nil || metadata.Issuer != issuer ||
		endpoint.Scheme != authority.Scheme || endpoint.Host != authority.Host ||
		endpoint.Path == "" || endpoint.User != nil || endpoint.Fragment != "" || endpoint.RawQuery != "" {
		return errors.New("untrusted ChatGPT revocation endpoint")
	}
	return m.request(ctx, endpoint.String(), url.Values{
		"token": {a.Refresh}, "token_type_hint": {"refresh_token"}, "client_id": {a.ClientID},
	}, nil)
}
