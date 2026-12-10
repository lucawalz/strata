package mirror

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

const testKeyBits = 2048

func testKey(t *testing.T) *rsa.PrivateKey {
	t.Helper()
	k, err := rsa.GenerateKey(rand.Reader, testKeyBits)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func pkcs1PEM(k *rsa.PrivateKey) []byte {
	return pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(k)})
}

func TestInstallationToken(t *testing.T) {
	key := testKey(t)
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		jwt := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		parts := strings.Split(jwt, ".")
		if len(parts) != 3 || r.Header.Get("X-GitHub-Api-Version") != "2022-11-28" || r.Header.Get("Accept") != "application/vnd.github+json" {
			t.Errorf("bad request headers %v", r.Header)
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		var header map[string]string
		var claims struct {
			Iat, Exp int64
			Iss      string
		}
		decode := func(s string, into any) {
			raw, err := base64.RawURLEncoding.DecodeString(s)
			if err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, into); err != nil {
				t.Fatal(err)
			}
		}
		decode(parts[0], &header)
		decode(parts[1], &claims)
		sig, _ := base64.RawURLEncoding.DecodeString(parts[2])
		sum := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
		if err := rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, sum[:], sig); err != nil {
			t.Errorf("signature: %v", err)
		}
		if header["alg"] != "RS256" || header["typ"] != "JWT" || claims.Iss != "client-1" {
			t.Errorf("header %v claims %+v", header, claims)
		}
		if claims.Exp-claims.Iat > int64((10*time.Minute).Seconds()) || claims.Iat > time.Now().Unix()-30 {
			t.Errorf("lifetime iat %d exp %d", claims.Iat, claims.Exp)
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /repos/o/n/installation":
			_, _ = w.Write([]byte(`{"id":42}`))
		case "POST /app/installations/42/access_tokens":
			if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"token":"ghs_x"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	pkcs8, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	for name, pemBytes := range map[string][]byte{
		"pkcs1": pkcs1PEM(key),
		"pkcs8": pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}),
	} {
		got, err := InstallationToken(context.Background(), srv.Client(), srv.URL, "client-1", pemBytes, "o/n")
		if err != nil || got != "ghs_x" {
			t.Fatalf("%s: token %q err %v", name, got, err)
		}
		want := map[string]any{
			"repositories": []any{"n"},
			"permissions":  map[string]any{"contents": "read", "issues": "read", "pull_requests": "read", "metadata": "read"},
		}
		if !reflect.DeepEqual(gotBody, want) {
			t.Errorf("%s: body %v", name, gotBody)
		}
	}
}

func TestInstallationTokenRejects(t *testing.T) {
	key := pkcs1PEM(testKey(t))
	if _, err := InstallationToken(context.Background(), http.DefaultClient, "http://unused", "c", key, "bad"); err == nil {
		t.Error("bad repo accepted")
	}
	if _, err := InstallationToken(context.Background(), http.DefaultClient, "http://unused", "c", []byte("nope"), "o/n"); err == nil {
		t.Error("bad key accepted")
	}
}
