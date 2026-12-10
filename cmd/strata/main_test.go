package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lucawalz/strata/internal/lifecycle"
)

const noteText = "---\nid: %s\ntype: concept\nstatus: active\nsummary: Synthetic summary.\n---\n\n# Title\n\nBody text long enough to pass the minimum size check here.\n"

func writeFile(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func repoWith(t *testing.T, caps string) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, root, "strata.yml", "caps:\n"+caps)
	writeFile(t, root, "notes/x.md", strings.Replace(noteText, "%s", "x", 1))
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return root
}

func exec1(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run(args, &out, &errb)
	return code, out.String(), errb.String()
}

const (
	okCaps   = "  target_min_chars: 1\n  target_max_chars: 1000\n  hard_max_chars: 2000\n"
	warnCaps = "  target_min_chars: 500\n  target_max_chars: 1000\n  hard_max_chars: 2000\n"
	failCaps = "  target_min_chars: 1\n  target_max_chars: 2\n  hard_max_chars: 3\n"
)

const eventTemplate = `{"comment":{"body":"@strata approve","user":{"id":%d,"type":"User"}},"issue":{"title":"T","body":"B"}}`

func TestConfigCommand(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "strata.yml", "owner_id: 9\nworker:\n  max_turns: 7\n")
	code, out, _ := exec1(t, "config", "--root", root)
	want := "owner_id=9\nworker_model=claude-sonnet-5-5\nworker_max_turns=7\nworker_timeout_minutes=30\n"
	if code != 0 || out != want {
		t.Errorf("code %d out %q", code, out)
	}
	writeFile(t, root, "strata.yml", "owner_id: 0\n")
	if code, _, _ := exec1(t, "config", "--root", root); code != 2 {
		t.Errorf("invalid config code %d", code)
	}
}

func TestCommandEvent(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "strata.yml", "owner_id: 9\n")
	writeFile(t, root, "ev.json", fmt.Sprintf(eventTemplate, 9))
	code, out, _ := exec1(t, "command", "--event", filepath.Join(root, "ev.json"), "--root", root)
	hash := lifecycle.SnapshotHash("T", "B")
	want := "verb=approve\nhash=" + hash + "\nmarker=" + lifecycle.ApprovalMarker(hash) + "\n"
	if code != 0 || out != want {
		t.Errorf("code %d out %q", code, out)
	}
	writeFile(t, root, "ev.json", fmt.Sprintf(eventTemplate, 5))
	if _, out, _ := exec1(t, "command", "--event", filepath.Join(root, "ev.json"), "--root", root); out != "verb=none\n" {
		t.Errorf("out %q", out)
	}
}

func TestCommandWithoutOwner(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "ev.json", fmt.Sprintf(eventTemplate, 9))
	code, _, errOut := exec1(t, "command", "--event", filepath.Join(root, "ev.json"), "--root", root)
	if code != 2 || !strings.Contains(errOut, "owner_id is not set in strata.yml") {
		t.Errorf("code %d err %q", code, errOut)
	}
}

func TestHoldCommand(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "strata.yml", "owner_id: 100\n")
	writeFile(t, root, "free.json", `["bug"]`)
	writeFile(t, root, "held.json", `["do-not-merge/hold"]`)
	writeFile(t, root, "removed.json", `[{"event":"labeled","label":{"name":"do-not-merge/hold"},"actor":{"id":200}},{"event":"unlabeled","label":{"name":"do-not-merge/hold"},"actor":{"id":300}}]`)
	writeFile(t, root, "empty.json", "[]")
	writeFile(t, root, "broken.json", "{")
	hold := func(labels, timeline string) (int, string) {
		code, out, _ := exec1(t, "hold", "--labels", filepath.Join(root, labels), "--timeline", filepath.Join(root, timeline), "--root", root)
		return code, out
	}
	if code, out := hold("free.json", "empty.json"); code != exitOK || out != "" {
		t.Fatalf("free: code %d out %q", code, out)
	}
	if code, out := hold("held.json", "empty.json"); code != exitFindings || !strings.Contains(out, "do-not-merge/hold") {
		t.Fatalf("label: code %d out %q", code, out)
	}
	if code, out := hold("free.json", "removed.json"); code != exitFindings || !strings.Contains(out, "300") {
		t.Fatalf("foreign removal: code %d out %q", code, out)
	}
	if code, _ := hold("broken.json", "empty.json"); code != exitUsage {
		t.Fatalf("invalid labels: code %d", code)
	}
	if code, _ := hold("free.json", "broken.json"); code != exitUsage {
		t.Fatalf("invalid timeline: code %d", code)
	}
	if code, _, _ := exec1(t, "hold", "--labels", filepath.Join(root, "free.json"), "--root", root); code != exitUsage {
		t.Fatalf("missing --timeline: code %d", code)
	}
	writeFile(t, root, "strata.yml", "owner_id: -1\n")
	if code, _ := hold("free.json", "empty.json"); code != exitUsage {
		t.Fatalf("invalid config: code %d", code)
	}
}

func TestQueueCommand(t *testing.T) {
	root := t.TempDir()
	good := lifecycle.ApprovalMarker(lifecycle.SnapshotHash("t", "b"))
	stale := lifecycle.ApprovalMarker(lifecycle.SnapshotHash("t", "old"))
	writeFile(t, root, "issues.json", fmt.Sprintf(`[
{"number":3,"title":"t","body":"b","comments":[{"author":"masonbot[bot]","body":%q,"created_at":"2026-12-02T00:00:00Z"}],"has_open_pr":false},
{"number":4,"title":"t","body":"b","comments":[{"author":"masonbot[bot]","body":%q,"created_at":"2026-12-01T00:00:00Z"}],"has_open_pr":false},
{"number":5,"title":"t","body":"b","comments":[{"author":"owner","body":%q,"created_at":"2026-11-01T00:00:00Z"}],"has_open_pr":false}
]`, good, stale, good))
	code, out, errOut := exec1(t, "queue", "--issues", filepath.Join(root, "issues.json"), "--bot", "masonbot[bot]")
	if code != exitOK || out != "refused=4\nnext=3\n" {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	if code, _, _ := exec1(t, "queue", "--issues", filepath.Join(root, "issues.json")); code != exitUsage {
		t.Fatalf("missing --bot: code %d", code)
	}
	if code, _, _ := exec1(t, "queue", "--issues", filepath.Join(root, "missing.json"), "--bot", "x"); code != exitUsage {
		t.Fatalf("missing file: code %d", code)
	}
}

func TestTreeExitCodes(t *testing.T) {
	cases := []struct {
		name string
		caps string
		code int
		want string
	}{
		{"clean", okCaps, 0, ""},
		{"warning", warnCaps, 0, "WARNING size notes/x.md"},
		{"error", failCaps, 1, "ERROR size notes/x.md"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, out, _ := exec1(t, "check", "tree", "--root", repoWith(t, c.caps))
			if code != c.code || !strings.Contains(out, c.want) {
				t.Errorf("code %d out %q", code, out)
			}
			if c.want == "" && out != "" {
				t.Errorf("out %q", out)
			}
		})
	}
}

func TestGithubFormat(t *testing.T) {
	code, out, _ := exec1(t, "check", "tree", "--format", "github", "--root", repoWith(t, failCaps))
	if code != 1 || !strings.Contains(out, "::error file=notes/x.md,line=1,title=size::") {
		t.Errorf("code %d out %q", code, out)
	}
}

func TestUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{},
		{"bogus"},
		{"check", "tree", "--nope"},
		{"check", "tree", "--format", "xml"},
		{"check", "diff", "--head", "HEAD"},
		{"audit", "--before", "a"},
	} {
		if code, _, _ := exec1(t, args...); code != 2 {
			t.Errorf("%v: code %d", args, code)
		}
	}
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

func TestDiffAndAuditMissingBase(t *testing.T) {
	root := repoWith(t, okCaps)
	gitIn(t, root, "init", "-q", "-b", "main")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "--no-gpg-sign", "-m", "c")
	head := gitIn(t, root, "rev-parse", "HEAD")
	missing := strings.Repeat("a", 40)

	code, _, errOut := exec1(t, "check", "diff", "--root", root, "--base", missing, "--head", head)
	if code != 2 || !strings.Contains(errOut, "base "+missing+" not found, fetch full history") {
		t.Errorf("diff: code %d err %q", code, errOut)
	}
	code, _, errOut = exec1(t, "audit", "--root", root, "--before", missing, "--after", head)
	if code != 2 || !strings.Contains(errOut, "not found, fetch full history") {
		t.Errorf("audit: code %d err %q", code, errOut)
	}
	if code, out, _ := exec1(t, "check", "diff", "--root", root, "--base", head, "--head", head); code != 0 {
		t.Errorf("same rev: code %d out %q", code, out)
	}
}

func TestGovernanceSummaryFile(t *testing.T) {
	root := repoWith(t, okCaps)
	gitIn(t, root, "init", "-q", "-b", "main")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "--no-gpg-sign", "-m", "c")
	base := gitIn(t, root, "rev-parse", "HEAD")
	writeFile(t, root, "AGENTS.md", "rules\n")
	gitIn(t, root, "add", "-f", "AGENTS.md")
	gitIn(t, root, "commit", "-q", "--no-gpg-sign", "-m", "g")
	summary := filepath.Join(t.TempDir(), "summary.md")
	t.Setenv("GITHUB_STEP_SUMMARY", summary)
	_, out, _ := exec1(t, "check", "diff", "--format", "github", "--root", root, "--base", base, "--head", "HEAD")
	got, _ := os.ReadFile(summary)
	if !strings.Contains(string(got), "AGENTS.md") || strings.Contains(out, "::notice") {
		t.Errorf("summary %q out %q", got, out)
	}
}

func TestCalibrateMissingKey(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	code, _, errb := exec1(t, "calibrate", "--model", "m", t.TempDir())
	if code != exitUsage || !strings.Contains(errb, "ANTHROPIC_API_KEY") {
		t.Fatalf("code %d stderr %q", code, errb)
	}
}

func TestMirrorUsageAndFailure(t *testing.T) {
	keyFile := filepath.Join(t.TempDir(), "missing.pem")
	t.Setenv("STRATA_APP_CLIENT_ID", "id")
	t.Setenv("STRATA_APP_PRIVATE_KEY_FILE", keyFile)
	dir := t.TempDir()
	for _, args := range [][]string{
		{"mirror"},
		{"mirror", "--repo", "bad", "--dir", dir},
		{"mirror", "--repo", "o/n"},
	} {
		if code, _, _ := exec1(t, args...); code != exitUsage {
			t.Errorf("%v: code %d", args, code)
		}
	}
	if code, _, errb := exec1(t, "mirror", "--repo", "o/n", "--dir", dir); code != exitFindings || errb == "" {
		t.Errorf("missing key file: code %d stderr %q", code, errb)
	}
	t.Setenv("STRATA_APP_CLIENT_ID", "")
	if code, _, errb := exec1(t, "mirror", "--repo", "o/n", "--dir", dir); code != exitUsage || !strings.Contains(errb, "STRATA_APP_CLIENT_ID") {
		t.Errorf("missing env: code %d stderr %q", code, errb)
	}
}
