package gira

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGitHubRemoteRepo(t *testing.T) {
	cases := []struct {
		name   string
		remote string
		want   string
	}{
		{name: "https", remote: "https://github.com/StatPan/gira.git", want: "StatPan/gira"},
		{name: "http", remote: "http://github.com/StatPan/gira.git", want: "StatPan/gira"},
		{name: "git", remote: "git://github.com/StatPan/gira.git", want: "StatPan/gira"},
		{name: "ssh scp", remote: "git@github.com:StatPan/gira.git", want: "StatPan/gira"},
		{name: "ssh url", remote: "ssh://git@github.com/StatPan/gira.git", want: "StatPan/gira"},
		{name: "git+ssh url", remote: "git+ssh://git@github.com/StatPan/gira.git", want: "StatPan/gira"},
		{name: "ssh+git url", remote: "ssh+git://git@github.com/StatPan/gira.git", want: "StatPan/gira"},
		{name: "ssh host port 443", remote: "ssh://git@ssh.github.com:443/StatPan/gira.git", want: "StatPan/gira"},
		{name: "git+ssh host port 443", remote: "git+ssh://git@ssh.github.com:443/StatPan/gira.git", want: "StatPan/gira"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo, err := ParseGitHubRemoteRepo(tc.remote)
			if err != nil {
				t.Fatalf("ParseGitHubRemoteRepo returned error: %v", err)
			}
			if repo.FullName() != tc.want {
				t.Fatalf("repo = %s, want %s", repo.FullName(), tc.want)
			}
		})
	}
}

func TestParseGitHubRemoteRepoRejectsUnsafeTransportSchemes(t *testing.T) {
	for _, remote := range []string{
		"file://github.com/StatPan/gira.git",
		"file:///tmp/github.com/StatPan/gira.git",
		"ftp://github.com/StatPan/gira.git",
		"ext::https://github.com/StatPan/gira.git",
		"https://ssh.github.com:443/StatPan/gira.git",
		"ssh://git@ssh.github.com:22/StatPan/gira.git",
		"ssh://git@ssh.github.com/StatPan/gira.git",
	} {
		if repo, err := ParseGitHubRemoteRepo(remote); err == nil {
			t.Fatalf("ParseGitHubRemoteRepo(%q) = %s, want scheme rejection", remote, repo.FullName())
		}
	}
}

func TestParseGitHubRemoteRepoRejectsLocalPathsThatMimicSCPRemotes(t *testing.T) {
	for _, remote := range []string{
		"repo/git@github.com:StatPan/gira.git",
		"./git@github.com:StatPan/gira.git",
		"dir/x@github.com:StatPan/gira.git",
	} {
		if repo, err := ParseGitHubRemoteRepo(remote); err == nil {
			t.Fatalf("ParseGitHubRemoteRepo(%q) = %s, want local path rejection", remote, repo.FullName())
		}
	}
}

func TestRepoContextFromGitOriginDistinguishesOperationalFailureFromAbsentOrigin(t *testing.T) {
	if _, ok, err := repoContextFromGitOrigin(".", repoContextTestRunner{errs: map[string]error{"git remote get-url origin": fmt.Errorf("error: No such remote 'origin'")}}); err != nil || ok {
		t.Fatalf("absent origin should return no repo without error: ok=%t err=%v", ok, err)
	}
	if _, _, err := repoContextFromGitOrigin(".", repoContextTestRunner{errs: map[string]error{"git remote get-url origin": fmt.Errorf("fatal: bad config line 1 in file .git/config")}}); err == nil {
		t.Fatal("operational git failure must not be treated as absent origin")
	}
}

func TestIsGitOriginAbsentErrorUsesExitCodesNotEnglishText(t *testing.T) {
	errNoRemote := exec.Command("sh", "-c", "echo 'erreur: distant introuvable' >&2; exit 2").Run()
	if !isGitOriginAbsentError(errNoRemote, t.TempDir()) {
		t.Fatalf("exit 2 must be recognized as absent origin without English text: %v", errNoRemote)
	}
	noRepo := t.TempDir()
	errNotRepo := exec.Command("sh", "-c", "echo 'fatal: pas un depot' >&2; exit 128").Run()
	if !isGitOriginAbsentError(errNotRepo, noRepo) {
		t.Fatalf("exit 128 outside checkout must be recognized as absent origin: %v", errNotRepo)
	}
	repoDir := t.TempDir()
	if err := os.Mkdir(filepath.Join(repoDir, ".git"), 0o755); err != nil {
		t.Fatalf("mkdir .git: %v", err)
	}
	if isGitOriginAbsentError(errNotRepo, repoDir) {
		t.Fatalf("exit 128 inside checkout must be treated as operational failure: %v", errNotRepo)
	}
}

func TestParseRepoRefAcceptsValidGitHubIdentifiers(t *testing.T) {
	for _, raw := range []string{
		"StatPan/gira",
		"owner-123/repo_name.v2",
		"github/.github",
		" OWNER/repo ",
	} {
		repo, err := ParseRepoRef(raw)
		if err != nil {
			t.Fatalf("ParseRepoRef(%q) returned error: %v", raw, err)
		}
		if repo.Owner == "" || repo.Name == "" || strings.ContainsAny(repo.Owner+repo.Name, `/\\`) {
			t.Fatalf("ParseRepoRef(%q) returned unsafe repo: %+v", raw, repo)
		}
	}
}

func TestParseRepoRefRejectsHostileOrInvalidIdentifiers(t *testing.T) {
	for _, raw := range []string{
		"../gira",
		"StatPan/../../gira",
		"StatPan\\gira",
		"StatPan/gira\\escape",
		"StatPan/gira\n",
		"StatPan/gira\x00",
		"Stat!Pan/gira",
		"StatPan/repo?",
		"StatPan/.",
		"StatPan/..",
	} {
		if _, err := ParseRepoRef(raw); err == nil {
			t.Fatalf("ParseRepoRef(%q) returned nil error", raw)
		}
	}
}

func TestResolveRepoContextOverrideWins(t *testing.T) {
	isolateDefaultGlobalConfig(t)
	repo, err := ResolveRepoContext("StatPan/override", repoContextTestRunner{
		errs: map[string]error{"git remote get-url origin": fmt.Errorf("should not be called")},
	})
	if err != nil {
		t.Fatalf("ResolveRepoContext returned error: %v", err)
	}
	if repo.FullName() != "StatPan/override" {
		t.Fatalf("repo = %s, want StatPan/override", repo.FullName())
	}
}

func TestResolveRepoContextFromHTTPSOrigin(t *testing.T) {
	isolateDefaultGlobalConfig(t)
	repo, err := ResolveRepoContext("", repoContextTestRunner{
		outputs: map[string][]byte{"git remote get-url origin": []byte("https://github.com/StatPan/gira.git\n")},
	})
	if err != nil {
		t.Fatalf("ResolveRepoContext returned error: %v", err)
	}
	if repo.FullName() != "StatPan/gira" {
		t.Fatalf("repo = %s, want StatPan/gira", repo.FullName())
	}
}

func TestResolveRepoContextOriginWinsOverRepoLocalConfig(t *testing.T) {
	isolateDefaultGlobalConfig(t)
	dir := t.TempDir()
	giraDir := filepath.Join(dir, ".gira")
	if err := os.MkdirAll(giraDir, 0o755); err != nil {
		t.Fatalf("mkdir .gira: %v", err)
	}
	if err := os.WriteFile(filepath.Join(giraDir, "config.yaml"), []byte("repo: StatPan/configured\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	repo, err := ResolveRepoContext("", repoContextTestRunner{
		outputs: map[string][]byte{"git remote get-url origin": []byte("https://github.com/StatPan/origin.git\n")},
	})
	if err != nil {
		t.Fatalf("ResolveRepoContext returned error: %v", err)
	}
	if repo.FullName() != "StatPan/origin" {
		t.Fatalf("repo = %s, want StatPan/origin", repo.FullName())
	}
}

func TestResolveRepoContextFromConfigFallback(t *testing.T) {
	isolateDefaultGlobalConfig(t)
	dir := t.TempDir()
	giraDir := filepath.Join(dir, ".gira")
	if err := os.MkdirAll(giraDir, 0o755); err != nil {
		t.Fatalf("mkdir .gira: %v", err)
	}
	if err := os.WriteFile(filepath.Join(giraDir, "config.yaml"), []byte("repo: StatPan/configured\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	repo, err := ResolveRepoContext("", repoContextTestRunner{
		errs: map[string]error{"git remote get-url origin": fmt.Errorf("error: No such remote 'origin'")},
	})
	if err != nil {
		t.Fatalf("ResolveRepoContext returned error: %v", err)
	}
	if repo.FullName() != "StatPan/configured" {
		t.Fatalf("repo = %s, want StatPan/configured", repo.FullName())
	}
}

func TestResolveRepoContextOverrideWinsOverConfig(t *testing.T) {
	isolateDefaultGlobalConfig(t)
	dir := t.TempDir()
	giraDir := filepath.Join(dir, ".gira")
	if err := os.MkdirAll(giraDir, 0o755); err != nil {
		t.Fatalf("mkdir .gira: %v", err)
	}
	if err := os.WriteFile(filepath.Join(giraDir, "config.yaml"), []byte("repo: StatPan/configured\n"), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(cwd) })

	repo, err := ResolveRepoContext("StatPan/override", repoContextTestRunner{
		errs: map[string]error{"git remote get-url origin": fmt.Errorf("should not be called")},
	})
	if err != nil {
		t.Fatalf("ResolveRepoContext returned error: %v", err)
	}
	if repo.FullName() != "StatPan/override" {
		t.Fatalf("repo = %s, want StatPan/override", repo.FullName())
	}
}

func TestResolveRepoContextLoadsGlobalRegistryFromOrigin(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "repos", "StatPan", "gira.yaml"), "repo: StatPan/gira\npath: /workspace/gira\naliases:\n  - gira\n")

	ctx, err := ResolveRepoContextDetails(RepoContextOptions{
		ConfigRoot: root,
		Runner: repoContextTestRunner{
			outputs: map[string][]byte{"git remote get-url origin": []byte("https://github.com/StatPan/gira.git\n")},
		},
	})
	if err != nil {
		t.Fatalf("ResolveRepoContextDetails returned error: %v", err)
	}
	if ctx.Repo.FullName() != "StatPan/gira" || ctx.Source != "git_origin" || ctx.GlobalRepo == nil || ctx.GlobalRepo.Path != "/workspace/gira" {
		t.Fatalf("unexpected repo context: %+v", ctx)
	}
}

func TestResolveRepoContextFromGlobalAlias(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "repos", "StatPan", "gira.yaml"), "repo: StatPan/gira\naliases:\n  - gira\n")

	ctx, err := ResolveRepoContextDetails(RepoContextOptions{
		RepoValue:  "gira",
		ConfigRoot: root,
		Runner:     repoContextTestRunner{errs: map[string]error{"git remote get-url origin": fmt.Errorf("alias should not call origin")}},
	})
	if err != nil {
		t.Fatalf("ResolveRepoContextDetails returned error: %v", err)
	}
	if ctx.Repo.FullName() != "StatPan/gira" || ctx.Source != "global_alias" {
		t.Fatalf("unexpected repo context: %+v", ctx)
	}
}

func TestResolveRepoContextFromGlobalPath(t *testing.T) {
	root := t.TempDir()
	checkout := filepath.Join(t.TempDir(), "gira")
	subdir := filepath.Join(checkout, "docs")
	if err := os.MkdirAll(subdir, 0o755); err != nil {
		t.Fatalf("mkdir checkout: %v", err)
	}
	writeTestFile(t, filepath.Join(root, "repos", "StatPan", "gira.yaml"), fmt.Sprintf("repo: StatPan/gira\npath: %s\n", filepath.ToSlash(checkout)))

	ctx, err := ResolveRepoContextDetails(RepoContextOptions{
		ConfigRoot: root,
		WorkDir:    subdir,
		Runner:     repoContextTestRunner{errs: map[string]error{"git -C " + subdir + " remote get-url origin": fmt.Errorf("error: No such remote 'origin'")}},
	})
	if err != nil {
		t.Fatalf("ResolveRepoContextDetails returned error: %v", err)
	}
	if ctx.Repo.FullName() != "StatPan/gira" || ctx.Source != "global_path" {
		t.Fatalf("unexpected repo context: %+v", ctx)
	}
}

func TestRepoRegistryGlobalPathMatchesPhysicalTraversalDirectory(t *testing.T) {
	dir := t.TempDir()
	root := t.TempDir()
	for _, suffix := range []string{"actual/sub", "actual/project", "project"} {
		if err := os.MkdirAll(filepath.Join(dir, suffix), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", suffix, err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "actual", "sub"), filepath.Join(dir, "link")); err != nil {
		t.Fatalf("symlink intermediate dir: %v", err)
	}
	registered := dir + string(filepath.Separator) + "link" + string(filepath.Separator) + ".." + string(filepath.Separator) + "project"
	writeTestFile(t, filepath.Join(root, "repos", "Org", "app.yaml"), fmt.Sprintf("repo: Org/app\npath: %s\n", filepath.ToSlash(registered)))
	for _, check := range []struct {
		workDir string
		want    bool
	}{
		{workDir: filepath.Join(dir, "actual", "project"), want: true},
		{workDir: filepath.Join(dir, "project"), want: false},
	} {
		_, ok, err := repoContextFromGlobalPath(root, check.workDir)
		if err != nil || ok != check.want {
			t.Fatalf("repoContextFromGlobalPath(%q) matched=%v want=%v err=%v", check.workDir, ok, check.want, err)
		}
	}
}

func TestResolveRepoContextFallbackUsesPhysicalWorkDirTraversal(t *testing.T) {
	for _, format := range []string{"yaml", "toml"} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			root := t.TempDir()
			actual := filepath.Join(dir, "actual")
			if err := os.MkdirAll(filepath.Join(actual, "sub"), 0o755); err != nil {
				t.Fatalf("mkdir actual checkout: %v", err)
			}
			if err := os.Symlink(filepath.Join(actual, "sub"), filepath.Join(dir, "link")); err != nil {
				t.Fatalf("symlink intermediate dir: %v", err)
			}
			if format == "yaml" {
				writeTestFile(t, filepath.Join(actual, ".gira", "config.yaml"), "repo: Org/actual\n")
				writeTestFile(t, filepath.Join(dir, ".gira", "config.yaml"), "repo: Org/lexical\n")
			} else {
				writeTestFile(t, filepath.Join(actual, ".gira", "config.toml"), "repo = \"Org/actual\"\n")
				writeTestFile(t, filepath.Join(dir, ".gira", "config.toml"), "repo = \"Org/lexical\"\n")
			}
			workDir := dir + string(filepath.Separator) + "link" + string(filepath.Separator) + ".."
			ctx, err := ResolveRepoContextDetails(RepoContextOptions{
				ConfigRoot: root,
				WorkDir:    workDir,
				Runner:     repoContextTestRunner{errs: map[string]error{"git -C " + workDir + " remote get-url origin": fmt.Errorf("fatal: No such remote 'origin'")}},
			})
			if err != nil {
				t.Fatalf("ResolveRepoContextDetails returned error: %v", err)
			}
			if ctx.Source != "repo_config" || ctx.Repo.Name != "actual" {
				t.Fatalf("fallback resolved %+v, want physical repo Org/actual", ctx)
			}
		})
	}
}

func TestResolveRepoContextMissingOriginReturnsRemediation(t *testing.T) {
	isolateDefaultGlobalConfig(t)
	_, err := ResolveRepoContext("", repoContextTestRunner{
		errs: map[string]error{"git remote get-url origin": fmt.Errorf("error: No such remote 'origin'")},
	})
	if err == nil {
		t.Fatal("ResolveRepoContext returned nil error, want remediation")
	}
	if !strings.Contains(err.Error(), "pass --repo OWNER/REPO") {
		t.Fatalf("error missing remediation: %v", err)
	}
}

func TestResolveRepoContextAmbiguousOriginReturnsRemediation(t *testing.T) {
	isolateDefaultGlobalConfig(t)
	_, err := ResolveRepoContext("", repoContextTestRunner{
		outputs: map[string][]byte{"git remote get-url origin": []byte("https://example.com/StatPan/gira.git\n")},
	})
	if err == nil {
		t.Fatal("ResolveRepoContext returned nil error, want remediation")
	}
	if !strings.Contains(err.Error(), "origin remote is not a GitHub OWNER/REPO URL") {
		t.Fatalf("error missing ambiguous origin guidance: %v", err)
	}
}

type repoContextTestRunner struct {
	outputs map[string][]byte
	errs    map[string]error
}

func isolateDefaultGlobalConfig(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
}

func (r repoContextTestRunner) Run(name string, args ...string) ([]byte, error) {
	key := name + " " + strings.Join(args, " ")
	if err, ok := r.errs[key]; ok {
		return nil, err
	}
	if out, ok := r.outputs[key]; ok {
		return out, nil
	}
	return nil, fmt.Errorf("unexpected call: %s", key)
}
