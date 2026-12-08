package chatgpt

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"
)

type identity struct {
	Issuer    string          `json:"iss"`
	Audience  json.RawMessage `json:"aud"`
	Party     string          `json:"azp"`
	Subject   string          `json:"sub"`
	Email     string          `json:"email"`
	Nonce     string          `json:"nonce"`
	Expiry    int64           `json:"exp"`
	IssuedAt  int64           `json:"iat"`
	NotBefore int64           `json:"nbf"`
}

func (m *Manager) verifyIdentity(ctx context.Context, token, clientID, nonce string) (identity, error) {
	var claims identity
	var header struct {
		Algorithm string   `json:"alg"`
		KeyID     string   `json:"kid"`
		Critical  []string `json:"crit"`
	}
	parts := strings.SplitN(token, ".", 4)
	if len(token) > 64<<10 || len(parts) != 3 ||
		decodeClaims(parts[0], &header) != nil || header.Algorithm != "RS256" ||
		header.KeyID == "" || len(header.Critical) != 0 {
		return claims, errors.New("invalid ChatGPT ID-token header")
	}
	key, err := m.signingKey(ctx, header.KeyID)
	if err != nil {
		return claims, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err != nil || rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return claims, errors.New("invalid ChatGPT ID-token signature")
	}
	if err := decodeClaims(parts[1], &claims); err != nil {
		return identity{}, errors.New("invalid ChatGPT ID-token claims")
	}
	var audience []string
	if json.Unmarshal(claims.Audience, &audience) != nil {
		var value string
		if json.Unmarshal(claims.Audience, &value) == nil {
			audience = []string{value}
		}
	}
	now := m.now()
	if claims.Issuer != issuer || claims.Subject == "" || !slices.Contains(audience, clientID) ||
		((len(audience) > 1 || claims.Party != "") && claims.Party != clientID) ||
		claims.Expiry == 0 || !now.Before(time.Unix(claims.Expiry, 0).Add(5*time.Second)) ||
		claims.IssuedAt == 0 || time.Unix(claims.IssuedAt, 0).After(now.Add(5*time.Second)) ||
		(claims.NotBefore != 0 && time.Unix(claims.NotBefore, 0).After(now.Add(5*time.Second))) ||
		nonce == "" || subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(nonce)) != 1 {
		return identity{}, errors.New("ChatGPT ID-token identity, expiry or nonce could not be verified")
	}
	return claims, nil
}

func decodeClaims(segment string, destination any) error {
	bytes, err := base64.RawURLEncoding.DecodeString(segment)
	if err != nil {
		return err
	}
	return json.Unmarshal(bytes, destination)
}

func (m *Manager) signingKey(ctx context.Context, id string) (*rsa.PublicKey, error) {
	var keys struct {
		Keys []struct {
			ID         string   `json:"kid"`
			Type       string   `json:"kty"`
			Algorithm  string   `json:"alg"`
			Use        string   `json:"use"`
			Operations []string `json:"key_ops"`
			Modulus    string   `json:"n"`
			Exponent   string   `json:"e"`
		} `json:"keys"`
	}
	if err := m.request(ctx, m.urls.jwks, nil, &keys); err != nil {
		return nil, err
	}
	var selected *rsa.PublicKey
	for _, key := range keys.Keys {
		if key.ID != id {
			continue
		}
		if selected != nil || key.Type != "RSA" ||
			(key.Algorithm != "" && key.Algorithm != "RS256") || (key.Use != "" && key.Use != "sig") ||
			(key.Operations != nil && !slices.Contains(key.Operations, "verify")) {
			return nil, errors.New("invalid or ambiguous ChatGPT signing key")
		}
		n, err := base64.RawURLEncoding.DecodeString(key.Modulus)
		e, expErr := base64.RawURLEncoding.DecodeString(key.Exponent)
		modulus, exponent := new(big.Int).SetBytes(n), new(big.Int).SetBytes(e)
		if err != nil || expErr != nil || modulus.BitLen() < 2048 || modulus.BitLen() > 8192 ||
			exponent.BitLen() > 31 || exponent.Int64() < 3 || exponent.Bit(0) == 0 {
			return nil, errors.New("invalid ChatGPT RSA signing key")
		}
		selected = &rsa.PublicKey{N: modulus, E: int(exponent.Int64())}
	}
	if selected == nil {
		return nil, errors.New("ChatGPT signing key is unknown")
	}
	return selected, nil
}
