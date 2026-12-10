package mirror

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

const testToken = "ghs_secret_token"

type fakeAPI struct {
	mu       sync.Mutex
	pageSize int
	data     map[string][]any
	failPath string
	server   *httptest.Server
}

func newFakeAPI(t *testing.T) *fakeAPI {
	t.Helper()
	f := &fakeAPI{pageSize: 100, data: map[string][]any{}}
	f.server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeAPI) set(path string, items ...any) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.data[path] = items
}

func (f *fakeAPI) fail(path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failPath = path
}

func (f *fakeAPI) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer "+testToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if r.URL.Path == f.failPath {
		http.Error(w, "boom", http.StatusInternalServerError)
		return
	}
	items := f.data[r.URL.Path]
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	start := min((page-1)*f.pageSize, len(items))
	end := min(start+f.pageSize, len(items))
	if end < len(items) {
		next := fmt.Sprintf("%s%s?per_page=100&state=all&page=%d", f.server.URL, r.URL.Path, page+1)
		w.Header().Set("Link", fmt.Sprintf("<%s>; rel=\"next\"", next))
	}
	out := items[start:end]
	if out == nil {
		out = []any{}
	}
	_ = json.NewEncoder(w).Encode(out)
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func commit(t *testing.T, work, name string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(work, name), []byte(name), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, work, "add", name)
	gitIn(t, work, "commit", "-q", "--no-gpg-sign", "-m", name)
	gitIn(t, work, "push", "-q", "origin", "main")
	return gitIn(t, work, "rev-parse", "HEAD")
}

func originRepo(t *testing.T) (work, cloneURL string) {
	t.Helper()
	root := t.TempDir()
	bare := filepath.Join(root, "origin.git")
	work = filepath.Join(root, "work")
	gitIn(t, root, "init", "-q", "--bare", "-b", "main", bare)
	gitIn(t, root, "init", "-q", "-b", "main", work)
	gitIn(t, work, "remote", "add", "origin", bare)
	return work, "file://" + bare
}

func options(f *fakeAPI, dir, cloneURL string) Options {
	return Options{Repo: "o/n", Dir: dir, Token: testToken, APIURL: f.server.URL, CloneURL: cloneURL, Client: f.server.Client()}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func seedBasic(f *fakeAPI) {
	f.set("/repos/o/n/issues", map[string]any{"number": 1, "title": "plain"}, map[string]any{"number": 2, "title": "pr", "pull_request": map[string]any{}})
	f.set("/repos/o/n/issues/1/comments", map[string]any{"id": 11})
	f.set("/repos/o/n/issues/2/comments", map[string]any{"id": 21})
	f.set("/repos/o/n/pulls/2/reviews", map[string]any{"id": 22})
	f.set("/repos/o/n/pulls/2/comments", map[string]any{"id": 23})
}

func TestRunFirstAndSecond(t *testing.T) {
	f := newFakeAPI(t)
	seedBasic(f)
	work, cloneURL := originRepo(t)
	first := commit(t, work, "a")
	dir := t.TempDir()
	if err := Run(context.Background(), options(f, dir, cloneURL)); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, filepath.Join(dir, "git"), "rev-parse", "HEAD"); got != first {
		t.Errorf("first head %s want %s", got, first)
	}
	var plain, pr map[string]json.RawMessage
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "issues", "1.json"))), &plain); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "issues", "2.json"))), &pr); err != nil {
		t.Fatal(err)
	}
	if len(plain) != 2 || plain["issue"] == nil || plain["comments"] == nil {
		t.Errorf("plain keys %v", plain)
	}
	if len(pr) != 4 || pr["reviews"] == nil || pr["review_comments"] == nil {
		t.Errorf("pr keys %v", pr)
	}
	if !strings.HasSuffix(readFile(t, filepath.Join(dir, "last-success")), "Z\n") {
		t.Error("last-success is not RFC 3339 UTC")
	}

	second := commit(t, work, "b")
	if err := Run(context.Background(), options(f, dir, cloneURL)); err != nil {
		t.Fatal(err)
	}
	if got := gitIn(t, filepath.Join(dir, "git"), "rev-parse", "HEAD"); got != second {
		t.Errorf("second head %s want %s", got, second)
	}
}

func TestRunPaginates(t *testing.T) {
	f := newFakeAPI(t)
	f.pageSize = 1
	seedBasic(f)
	f.set("/repos/o/n/issues/1/comments", map[string]any{"id": 11}, map[string]any{"id": 12}, map[string]any{"id": 13})
	work, cloneURL := originRepo(t)
	commit(t, work, "a")
	dir := t.TempDir()
	if err := Run(context.Background(), options(f, dir, cloneURL)); err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Comments []json.RawMessage `json:"comments"`
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(dir, "issues", "1.json"))), &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Comments) != 3 {
		t.Errorf("comments %d want 3", len(doc.Comments))
	}
	if _, err := os.Stat(filepath.Join(dir, "issues", "2.json")); err != nil {
		t.Errorf("second page issue missing: %v", err)
	}
}

func TestRunFailureKeepsPrevious(t *testing.T) {
	f := newFakeAPI(t)
	seedBasic(f)
	work, cloneURL := originRepo(t)
	commit(t, work, "a")
	dir := t.TempDir()
	if err := Run(context.Background(), options(f, dir, cloneURL)); err != nil {
		t.Fatal(err)
	}
	oneBefore := readFile(t, filepath.Join(dir, "issues", "1.json"))
	twoBefore := readFile(t, filepath.Join(dir, "issues", "2.json"))
	stampBefore := readFile(t, filepath.Join(dir, "last-success"))

	f.set("/repos/o/n/issues/1/comments", map[string]any{"id": 99})
	f.fail("/repos/o/n/issues/2/comments")
	if err := Run(context.Background(), options(f, dir, cloneURL)); err == nil {
		t.Fatal("failing export returned nil")
	}
	if got := readFile(t, filepath.Join(dir, "issues", "1.json")); got != oneBefore {
		t.Errorf("1.json changed: %s", got)
	}
	if got := readFile(t, filepath.Join(dir, "issues", "2.json")); got != twoBefore {
		t.Errorf("2.json changed: %s", got)
	}
	if got := readFile(t, filepath.Join(dir, "last-success")); got != stampBefore {
		t.Errorf("last-success changed: %s", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "issues.new")); err == nil {
		t.Error("issues.new left behind")
	}
}

func TestRunRecoversLeftovers(t *testing.T) {
	f := newFakeAPI(t)
	seedBasic(f)
	work, cloneURL := originRepo(t)
	commit(t, work, "a")
	dir := t.TempDir()
	for _, p := range []string{"issues.new/9.json", "issues.old/8.json"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f.fail("/repos/o/n/issues")
	if err := Run(context.Background(), options(f, dir, cloneURL)); err == nil {
		t.Fatal("expected failure")
	}
	if _, err := os.Stat(filepath.Join(dir, "issues", "8.json")); err != nil {
		t.Errorf("previous tree not restored from issues.old: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "issues.new")); err == nil {
		t.Error("issues.new left behind")
	}
}

func TestTokenNotInGitConfig(t *testing.T) {
	f := newFakeAPI(t)
	seedBasic(f)
	work, cloneURL := originRepo(t)
	commit(t, work, "a")
	dir := t.TempDir()
	if err := Run(context.Background(), options(f, dir, cloneURL)); err != nil {
		t.Fatal(err)
	}
	commit(t, work, "b")
	if err := Run(context.Background(), options(f, dir, cloneURL)); err != nil {
		t.Fatal(err)
	}
	cfg := strings.ToLower(readFile(t, filepath.Join(dir, "git", "config")))
	if strings.Contains(cfg, testToken) || strings.Contains(cfg, "extraheader") || strings.Contains(cfg, "authorization") {
		t.Errorf("credentials in git config:\n%s", cfg)
	}
}

func TestGitCommandKeepsTokenOutOfArgv(t *testing.T) {
	cmd := gitCommand(context.Background(), testToken, "clone", "--mirror", "https://example.com/o/n.git", "dir")
	credentials := base64.StdEncoding.EncodeToString([]byte(gitAuthUser + ":" + testToken))
	for _, arg := range cmd.Args {
		if strings.Contains(arg, testToken) || strings.Contains(arg, credentials) || strings.Contains(strings.ToLower(arg), "authorization") {
			t.Errorf("argv carries credentials: %q", arg)
		}
	}
	env := strings.Join(cmd.Env, "\n")
	for _, want := range []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic " + credentials} {
		if !strings.Contains(env, want) {
			t.Errorf("env lacks %q", want)
		}
	}
}

func runAgainstServer(t *testing.T, handler http.HandlerFunc) error {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	work, cloneURL := originRepo(t)
	commit(t, work, "a")
	o := Options{Repo: "o/n", Dir: t.TempDir(), Token: testToken, APIURL: srv.URL, CloneURL: cloneURL, Client: srv.Client()}
	return Run(context.Background(), o)
}

func TestRunRejectsRepeatedNextLink(t *testing.T) {
	var self string
	err := runAgainstServer(t, func(w http.ResponseWriter, r *http.Request) {
		self = "http://" + r.Host + r.URL.RequestURI()
		w.Header().Set("Link", fmt.Sprintf("<%s>; rel=\"next\"", self))
		_, _ = w.Write([]byte("[]"))
	})
	if err == nil || !strings.Contains(err.Error(), "repeats") {
		t.Fatalf("err %v", err)
	}
}

func TestRunCapsPages(t *testing.T) {
	f := newFakeAPI(t)
	f.pageSize = 1
	items := make([]any, maxPages+1)
	for i := range items {
		items[i] = map[string]any{"number": i + 1}
	}
	f.set("/repos/o/n/issues", items...)
	work, cloneURL := originRepo(t)
	commit(t, work, "a")
	err := Run(context.Background(), options(f, t.TempDir(), cloneURL))
	if err == nil || !strings.Contains(err.Error(), "pages") {
		t.Fatalf("err %v", err)
	}
}

func TestRunRejectsForeignNextLink(t *testing.T) {
	var foreignHits atomic.Int32
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		foreignHits.Add(1)
		_, _ = w.Write([]byte("[]"))
	}))
	t.Cleanup(foreign.Close)
	err := runAgainstServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Link", fmt.Sprintf("<%s/x>; rel=\"next\"", foreign.URL))
		_, _ = w.Write([]byte("[]"))
	})
	if err == nil || foreignHits.Load() != 0 {
		t.Fatalf("err %v foreign hits %d", err, foreignHits.Load())
	}
}
