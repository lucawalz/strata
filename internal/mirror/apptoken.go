package mirror

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	jwtBackdate  = 60 * time.Second
	jwtLifetime  = 9 * time.Minute
	acceptHeader = "application/vnd.github+json"
	apiVersion   = "2022-11-28"
	readAccess   = "read"
)

var tokenPermissions = map[string]string{
	"contents":      readAccess,
	"issues":        readAccess,
	"pull_requests": readAccess,
	"metadata":      readAccess,
}

func ParseRepo(repo string) (owner, name string, err error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("repository %q must be OWNER/NAME", repo)
	}
	return owner, name, nil
}

func parseKey(key []byte) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode(key)
	if block == nil {
		return nil, errors.New("private key is not PEM encoded")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("private key: %w", err)
	}
	k, ok := parsed.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("private key is not RSA")
	}
	return k, nil
}

func signJWT(clientID string, key *rsa.PrivateKey, now time.Time) (string, error) {
	enc := base64.RawURLEncoding
	header, _ := json.Marshal(map[string]string{"alg": "RS256", "typ": "JWT"})
	claims, _ := json.Marshal(map[string]any{
		"iat": now.Add(-jwtBackdate).Unix(),
		"exp": now.Add(jwtLifetime).Unix(),
		"iss": clientID,
	})
	signing := enc.EncodeToString(header) + "." + enc.EncodeToString(claims)
	sum := sha256.Sum256([]byte(signing))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, sum[:])
	if err != nil {
		return "", err
	}
	return signing + "." + enc.EncodeToString(sig), nil
}

func doJSON(ctx context.Context, client *http.Client, method, url, bearer string, body, out any) (http.Header, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", acceptHeader)
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	req.Header.Set("Authorization", "Bearer "+bearer)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return nil, fmt.Errorf("%s %s: status %d", method, url, resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return nil, fmt.Errorf("%s %s: %w", method, url, err)
	}
	return resp.Header, nil
}

func InstallationToken(ctx context.Context, client *http.Client, apiURL, clientID string, key []byte, repo string) (string, error) {
	owner, name, err := ParseRepo(repo)
	if err != nil {
		return "", err
	}
	parsed, err := parseKey(key)
	if err != nil {
		return "", err
	}
	jwt, err := signJWT(clientID, parsed, time.Now())
	if err != nil {
		return "", err
	}
	var installation struct {
		ID int64 `json:"id"`
	}
	if _, err := doJSON(ctx, client, http.MethodGet, fmt.Sprintf("%s/repos/%s/%s/installation", apiURL, owner, name), jwt, nil, &installation); err != nil {
		return "", err
	}
	request := map[string]any{"repositories": []string{name}, "permissions": tokenPermissions}
	var token struct {
		Token string `json:"token"`
	}
	if _, err := doJSON(ctx, client, http.MethodPost, fmt.Sprintf("%s/app/installations/%d/access_tokens", apiURL, installation.ID), jwt, request, &token); err != nil {
		return "", err
	}
	if token.Token == "" {
		return "", errors.New("installation token response has no token")
	}
	return token.Token, nil
}
