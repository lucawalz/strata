package mirror

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	gitDirName      = "git"
	issuesDirName   = "issues"
	issuesNewSuffix = ".new"
	issuesOldSuffix = ".old"
	lastSuccessName = "last-success"
	tempPrefix      = ".tmp-"
	dirMode         = 0o755
	fileMode        = 0o644
	perPage         = "per_page=100"
	gitAuthUser     = "x-access-token"
	maxPages        = 1000
)

var nextLink = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

type Options struct {
	Repo     string
	Dir      string
	Token    string
	APIURL   string
	CloneURL string
	Client   *http.Client
}

func Run(ctx context.Context, o Options) error {
	owner, name, err := ParseRepo(o.Repo)
	if err != nil {
		return err
	}
	if o.Dir == "" || o.Token == "" || o.APIURL == "" || o.CloneURL == "" {
		return errors.New("mirror needs dir, token, api url and clone url")
	}
	if o.Client == nil {
		o.Client = http.DefaultClient
	}
	o.Repo = owner + "/" + name
	if err := os.MkdirAll(o.Dir, dirMode); err != nil {
		return err
	}
	issues := filepath.Join(o.Dir, issuesDirName)
	if err := recoverLeftovers(issues); err != nil {
		return err
	}
	if err := syncGit(ctx, o); err != nil {
		return err
	}
	if err := exportIssues(ctx, o, issues); err != nil {
		return err
	}
	stamp := time.Now().UTC().Format(time.RFC3339) + "\n"
	return writeAtomic(filepath.Join(o.Dir, lastSuccessName), []byte(stamp))
}

func recoverLeftovers(issues string) error {
	oldDir := issues + issuesOldSuffix
	if err := os.RemoveAll(issues + issuesNewSuffix); err != nil {
		return err
	}
	if _, err := os.Stat(issues); errors.Is(err, fs.ErrNotExist) {
		if err := os.Rename(oldDir, issues); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return os.RemoveAll(oldDir)
}

func gitCommand(ctx context.Context, token string, args ...string) *exec.Cmd {
	credentials := base64.StdEncoding.EncodeToString([]byte(gitAuthUser + ":" + token))
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.extraHeader", "GIT_CONFIG_VALUE_0=Authorization: Basic "+credentials)
	return cmd
}

func runGit(ctx context.Context, token string, args ...string) error {
	out, err := gitCommand(ctx, token, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("git: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func syncGit(ctx context.Context, o Options) error {
	gitDir := filepath.Join(o.Dir, gitDirName)
	if _, err := os.Stat(filepath.Join(gitDir, "HEAD")); err == nil {
		return runGit(ctx, o.Token, "-C", gitDir, "remote", "update", "--prune")
	}
	if err := os.RemoveAll(gitDir); err != nil {
		return err
	}
	if err := runGit(ctx, o.Token, "clone", "--mirror", o.CloneURL, gitDir); err != nil {
		return errors.Join(err, os.RemoveAll(gitDir))
	}
	return nil
}

func writeAtomic(path string, data []byte) error {
	tmp := filepath.Join(filepath.Dir(path), tempPrefix+filepath.Base(path))
	if err := os.WriteFile(tmp, data, fileMode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func fetchAll(ctx context.Context, o Options, path string) ([]json.RawMessage, error) {
	items := []json.RawMessage{}
	url := o.APIURL + path
	visited := map[string]bool{}
	for url != "" {
		if visited[url] {
			return nil, fmt.Errorf("pagination link %q repeats", url)
		}
		if len(visited) >= maxPages {
			return nil, fmt.Errorf("%s exceeds %d pages", path, maxPages)
		}
		visited[url] = true
		var page []json.RawMessage
		header, err := doJSON(ctx, o.Client, http.MethodGet, url, o.Token, nil, &page)
		if err != nil {
			return nil, err
		}
		items = append(items, page...)
		url = ""
		if m := nextLink.FindStringSubmatch(header.Get("Link")); m != nil {
			if !strings.HasPrefix(m[1], o.APIURL+"/") {
				return nil, fmt.Errorf("pagination link %q leaves the API host", m[1])
			}
			url = m[1]
		}
	}
	return items, nil
}

func exportIssues(ctx context.Context, o Options, issues string) (err error) {
	newDir := issues + issuesNewSuffix
	if err := os.MkdirAll(newDir, dirMode); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.RemoveAll(newDir))
		}
	}()
	list, err := fetchAll(ctx, o, "/repos/"+o.Repo+"/issues?state=all&"+perPage)
	if err != nil {
		return err
	}
	for _, raw := range list {
		if err := exportIssue(ctx, o, newDir, raw); err != nil {
			return err
		}
	}
	oldDir := issues + issuesOldSuffix
	if _, statErr := os.Stat(issues); statErr == nil {
		if err := os.Rename(issues, oldDir); err != nil {
			return err
		}
	}
	if err := os.Rename(newDir, issues); err != nil {
		return err
	}
	return os.RemoveAll(oldDir)
}

func exportIssue(ctx context.Context, o Options, dir string, raw json.RawMessage) error {
	var head struct {
		Number      int       `json:"number"`
		PullRequest *struct{} `json:"pull_request"`
	}
	if err := json.Unmarshal(raw, &head); err != nil {
		return err
	}
	if head.Number < 1 {
		return errors.New("issue without a number")
	}
	n := strconv.Itoa(head.Number)
	base := "/repos/" + o.Repo
	doc := map[string]any{"issue": raw}
	parts := []struct{ key, path string }{{"comments", base + "/issues/" + n + "/comments?" + perPage}}
	if head.PullRequest != nil {
		parts = append(parts,
			struct{ key, path string }{"reviews", base + "/pulls/" + n + "/reviews?" + perPage},
			struct{ key, path string }{"review_comments", base + "/pulls/" + n + "/comments?" + perPage})
	}
	for _, p := range parts {
		items, err := fetchAll(ctx, o, p.path)
		if err != nil {
			return err
		}
		doc[p.key] = items
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(dir, n+".json"), data)
}
