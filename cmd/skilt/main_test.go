package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorlacorte/skilt/internal/catalog"
	"github.com/victorlacorte/skilt/internal/render"
)

// TestMain lets a test run main, as the command, in a process of its own.
func TestMain(m *testing.M) {
	if os.Getenv("SKILT_TEST_MAIN") != "" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// env is a temporary home, catalog and upstream repository. Git's insteadOf
// setting redirects GitHub URLs to the local upstream.
type env struct {
	t                       *testing.T
	home, catalog, upstream string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	e := &env{t, filepath.Join(root, "home"), filepath.Join(root, "config/skilt"), filepath.Join(root, "remotes/acme/skills.git")}
	for _, dir := range []string{e.home, e.catalog, e.upstream} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range map[string]string{
		"HOME": e.home, "XDG_CONFIG_HOME": filepath.Dir(e.catalog),
		"GIT_CONFIG_GLOBAL": os.DevNull, "GIT_CONFIG_NOSYSTEM": "1",
		"GIT_CONFIG_COUNT":   "1",
		"GIT_CONFIG_KEY_0":   "url.file://" + filepath.Join(root, "remotes") + "/.insteadOf",
		"GIT_CONFIG_VALUE_0": "https://github.com/",
		"GIT_AUTHOR_NAME":    "t", "GIT_AUTHOR_EMAIL": "t@example.com",
		"GIT_COMMITTER_NAME": "t", "GIT_COMMITTER_EMAIL": "t@example.com",
	} {
		t.Setenv(k, v)
	}
	e.git("init", "-q", "-b", "main")
	e.release("one", "v1.0.0")
	e.setCatalog(acme("", review))
	return e
}

func (e *env) git(args ...string) string {
	e.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = e.upstream
	out, err := cmd.CombinedOutput()
	if err != nil {
		e.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (e *env) write(name, data string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(name, []byte(data), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) read(name string) string {
	e.t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		e.t.Fatal(err)
	}
	return string(data)
}

func (e *env) release(body, tag string) string {
	e.t.Helper()
	e.write(filepath.Join(e.upstream, "skills/review/SKILL.md"), "---\nname: review\n---\n"+body+"\n")
	e.git("add", ".")
	e.git("commit", "-q", "-m", body)
	if tag != "" {
		e.git("tag", "-a", tag, "-m", tag)
	}
	return e.git("rev-parse", "HEAD")
}

// review is the member of a repository's skills for the one upstream starts with.
const review = `"review": "skills/review"`

// acme lists skills, as "name": "path" members, under https://github.com/acme/skills.
func acme(ref, skills string) string {
	return fmt.Sprintf(`"https://github.com/acme/skills": {"ref": %q, "skills": {%s}}`, ref, skills)
}

// setCatalog writes a catalog with the given repositories.
func (e *env) setCatalog(repos string) {
	e.write(filepath.Join(e.catalog, "catalog.json"), "{"+repos+"}")
}

// locked reads the lockfile, and fails on any field that skilt does not write.
func (e *env) locked() catalog.Lock {
	e.t.Helper()
	var lock catalog.Lock
	if err := catalog.ReadJSON(e.lock(), &lock); err != nil {
		e.t.Fatal(err)
	}
	return lock
}

func (e *env) installed(name string) string {
	return filepath.Join(e.home, ".agents/skills", name, "SKILL.md")
}
func (e *env) skill() string { return e.installed("review") }
func (e *env) lock() string  { return filepath.Join(e.catalog, "catalog.lock.json") }

const reviewLink = "../../.agents/skills/review"

func (e *env) claude(name string) string { return filepath.Join(e.home, ".claude/skills", name) }

func (e *env) symlink(target, link string) {
	e.t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		e.t.Fatal(err)
	}
}

// linked checks the link ~/.claude/skills/name; an empty target means that there
// is nothing at all.
func (e *env) linked(name, target string) {
	e.t.Helper()
	got, err := os.Readlink(e.claude(name))
	if target == "" && !os.IsNotExist(err) {
		e.t.Fatalf("%s exists: %q %v", name, got, err)
	}
	if target != "" && got != target {
		e.t.Fatalf("%s links to %q, want %q: %v", name, got, target, err)
	}
}

func (e *env) run(stdin string, args ...string) (string, error) {
	var out bytes.Buffer
	err := run(context.Background(), args, strings.NewReader(stdin), stdin != "", &out, &out)
	return out.String(), err
}

func (e *env) ok(stdin string, args ...string) string {
	e.t.Helper()
	out, err := e.run(stdin, args...)
	if err != nil {
		e.t.Fatalf("skilt %v: %v\n%s", args, err, out)
	}
	return out
}

func (e *env) fails(want, stdin string, args ...string) {
	e.t.Helper()
	out, err := e.run(stdin, args...)
	if err == nil || !strings.Contains(err.Error(), want) {
		e.t.Fatalf("skilt %v: got error %v, want %q\n%s", args, err, want, out)
	}
}

func contains(t *testing.T, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Fatalf("got %q, want it to contain %q", got, want)
	}
}

func TestSyncLocksDefaultBranch(t *testing.T) {
	e := newEnv(t)
	want := e.release("unreleased", "") // Newer than the only tag.

	contains(t, e.ok("", "status"), "not locked")
	e.ok("y\n", "sync")
	contains(t, e.read(e.skill()), "unreleased")
	repo := e.locked()["https://github.com/acme/skills"]
	if repo.Ref != "" || repo.ResolvedRef != "HEAD" || repo.Commit != want || repo.Skills["review"].Path != "skills/review" {
		t.Fatalf("got lock %+v", repo)
	}
	contains(t, e.ok("", "status"), "ok")

	// A newer commit does not move the lock, and being in sync needs no network.
	e.release("newer", "v2.0.0")
	before := e.read(e.lock())
	if err := os.Rename(e.upstream, e.upstream+".gone"); err != nil {
		t.Fatal(err)
	}
	contains(t, e.ok("", "sync"), "Everything is in sync")
	if e.read(e.lock()) != before {
		t.Fatal("the lock moved")
	}
}

func TestSyncLocksRef(t *testing.T) {
	e := newEnv(t)
	first := e.git("rev-parse", "HEAD")
	second := e.release("two", "")
	for _, tc := range []struct{ ref, resolved, commit, body string }{
		{"v1.0.0", "refs/tags/v1.0.0", first, "one"},
		{"main", "refs/heads/main", second, "two"},
		{first, "", first, "one"},
	} {
		e.setCatalog(acme(tc.ref, review))
		e.ok("", "sync", "--force")
		contains(t, e.read(e.skill()), tc.body)
		repo := e.locked()["https://github.com/acme/skills"]
		if repo.Ref != tc.ref || repo.ResolvedRef != tc.resolved || repo.Commit != tc.commit {
			t.Fatalf("ref %s: got lock %+v", tc.ref, repo)
		}
	}
}

func TestSyncAddsSkillsAtTheLockedCommit(t *testing.T) {
	e := newEnv(t)
	e.ok("y\n", "sync")
	first := e.git("rev-parse", "HEAD")
	e.write(filepath.Join(e.upstream, "skills/other/SKILL.md"), "---\nname: other\n---\n")
	e.release("two", "")

	lock := e.read(e.lock())
	e.setCatalog(acme("", review+`, "other": "skills/other"`))
	e.fails(`other: https://github.com/acme/skills has no "skills/other" at `+first+"; to move to the latest commit, run skilt upgrade https://github.com/acme/skills", "", "sync")
	if e.read(e.lock()) != lock {
		t.Fatal("the lock changed")
	}

	e.setCatalog(acme("", review+`, "again": "skills/review"`))
	e.ok("y\n", "sync")
	contains(t, e.read(e.installed("again")), "one")
	if got := e.locked()["https://github.com/acme/skills"]; got.Commit != first || len(got.Skills) != 2 {
		t.Fatalf("got lock %+v", got)
	}

	// Only a full sync drops a skill that left the catalog from the lockfile.
	e.setCatalog(acme("", review))
	e.ok("", "sync", "review")
	if got := e.locked()["https://github.com/acme/skills"].Skills; len(got) != 2 {
		t.Fatalf("got skills %+v", got)
	}
	e.ok("y\n", "sync")
	if got := e.locked()["https://github.com/acme/skills"].Skills; len(got) != 1 {
		t.Fatalf("got skills %+v", got)
	}
}

func TestSyncSuggestsNoUpgradeForACommitPin(t *testing.T) {
	e := newEnv(t)
	first := e.git("rev-parse", "HEAD")
	e.setCatalog(acme(first, review))
	e.ok("", "sync", "--force")

	e.setCatalog(acme(first, review+`, "other": "skills/other"`))
	_, err := e.run("", "sync")
	want := `other: https://github.com/acme/skills has no "skills/other" at ` + first
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestSyncRelocksWholeRepository(t *testing.T) {
	e := newEnv(t)
	first := e.git("rev-parse", "HEAD")
	e.git("clone", "-q", "--bare", ".", "../other.git")
	other := `, "https://github.com/acme/other": {"skills": {"third": "skills/review"}}`
	both := review + `, "again": "skills/review"`
	e.setCatalog(acme("", both) + other)
	// A repository locked for the first time installs only the named skills.
	e.ok("y\n", "sync", "review")
	if _, err := os.Stat(e.installed("again")); !os.IsNotExist(err) {
		t.Fatalf("installed a skill that was not named: %v", err)
	}
	e.ok("y\n", "sync")
	second := e.release("two", "")

	// A commit that moves takes all of the repository's skills with it.
	e.setCatalog(acme("main", both) + other)
	out := e.ok("y\n", "sync", "review")
	asksOnce(t, out)
	contains(t, out, "update again\nupdate review\n")
	contains(t, e.read(e.skill()), "two")
	contains(t, e.read(e.installed("again")), "two")
	lock := e.locked()
	if got := lock["https://github.com/acme/skills"]; got.Commit != second || len(got.Skills) != 2 {
		t.Fatalf("got lock %+v", got)
	}
	if got := lock["https://github.com/acme/other"].Commit; got != first {
		t.Fatalf("https://github.com/acme/other moved to %s", got)
	}
}

func TestSyncReinstallsLockedCommit(t *testing.T) {
	e := newEnv(t)
	e.ok("y\n", "sync")
	e.release("two", "v2.0.0")
	if err := os.RemoveAll(filepath.Dir(e.skill())); err != nil {
		t.Fatal(err)
	}
	contains(t, e.ok("", "status"), "missing")
	e.ok("y\n", "sync")
	contains(t, e.read(e.skill()), "one")
}

func TestCatalogLocation(t *testing.T) {
	e := newEnv(t)
	fallback := filepath.Join(e.home, ".config/skilt/catalog.json")
	t.Setenv("SKILT_CATALOG", e.catalog) // No longer read.
	// From here, a wrongly honored relative "config" would find the catalog.
	t.Chdir(filepath.Dir(filepath.Dir(e.catalog)))
	for _, xdg := range []string{"", "config"} {
		t.Setenv("XDG_CONFIG_HOME", xdg)
		e.fails("no catalog at "+fallback+"; see https://github.com/victorlacorte/skilt#readme", "", "status")
		contains(t, e.ok("", "status", "--catalog", e.catalog), "review")
	}
	e.write(fallback, e.read(filepath.Join(e.catalog, "catalog.json")))
	contains(t, e.ok("", "status"), "review")
}

func TestSyncWritesThroughSymlinkedLock(t *testing.T) {
	e := newEnv(t)
	target := filepath.Join(filepath.Dir(e.catalog), "stowed.lock.json")
	e.write(target, `{}`)
	// Relative, as stow makes them.
	if err := os.Symlink("../stowed.lock.json", e.lock()); err != nil {
		t.Fatal(err)
	}
	linked := func() {
		t.Helper()
		if got, err := os.Readlink(e.lock()); err != nil || got != "../stowed.lock.json" {
			t.Fatalf("the link was replaced: %q %v", got, err)
		}
	}
	e.ok("y\n", "sync")
	linked()
	contains(t, e.read(target), `"https://github.com/acme/skills"`)

	// A dangling link is an error, not something to replace with a file.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	e.fails(e.lock()+": ", "y\n", "sync")
	linked()
}

func TestSyncRejectsLockMismatch(t *testing.T) {
	e := newEnv(t)
	e.ok("y\n", "sync")
	other := e.release("two", "")
	first := e.git("rev-parse", "v1.0.0^{commit}")
	e.write(e.lock(), strings.ReplaceAll(e.read(e.lock()), first, other))
	os.RemoveAll(filepath.Dir(e.skill()))
	e.fails("does not match the lockfile", "", "sync")
}

func TestSyncRejectsInvalidLock(t *testing.T) {
	e := newEnv(t)
	e.ok("y\n", "sync")
	e.release("two", "")
	lock := e.read(e.lock())
	for _, tc := range []struct{ old, new, want string }{
		{"https://github.com/", "", `invalid repository "acme/skills"`},
		{`"digest"`, `"extra": 1, "digest"`, "unknown object member"},
	} {
		bad := strings.Replace(lock, tc.old, tc.new, 1)
		e.write(e.lock(), bad)
		e.fails(tc.want, "", "sync", "--force")
		contains(t, e.read(e.skill()), "one")
		if e.read(e.lock()) != bad {
			t.Fatal("the lock changed")
		}
	}
}

func TestSyncAsksBeforeUpdating(t *testing.T) {
	e := newEnv(t)
	e.ok("y\n", "sync")
	e.release("two", "v2.0.0")
	e.setCatalog(acme("main", review))
	lock := e.read(e.lock())

	unchanged := func() {
		t.Helper()
		contains(t, e.read(e.skill()), "one")
		if e.read(e.lock()) != lock {
			t.Fatal("the lock changed")
		}
	}
	e.fails("needs confirmation", "", "sync")
	unchanged()
	out := e.ok("", "sync", "--dry-run", "review")
	contains(t, out, "--- installed/review/SKILL.md")
	contains(t, out, "-one")
	contains(t, out, "+two")
	unchanged()

	e.ok("n\n", "sync")
	contains(t, e.read(e.skill()), "one")
	contains(t, e.ok("", "status"), "outdated")

	e.ok("y\n", "sync")
	contains(t, e.read(e.skill()), "two")
	contains(t, e.ok("", "status"), "ok")
}

func TestSyncProtectsLocalEdits(t *testing.T) {
	e := newEnv(t)
	e.ok("y\n", "sync")
	e.write(e.skill(), "mine\n")
	contains(t, e.ok("", "status"), "modified")
	e.fails("needs confirmation", "", "sync")
	contains(t, e.ok("n\n", "sync"), "discards local edits")
	contains(t, e.read(e.skill()), "mine")
	e.ok("", "sync", "-force")
	contains(t, e.read(e.skill()), "one")
}

func TestSyncDetectsEditsMadeDuringPrompt(t *testing.T) {
	e := newEnv(t)
	both := review + `, "again": "skills/review"`
	e.setCatalog(acme("", both))
	e.ok("y\n", "sync")
	e.release("two", "v2.0.0")
	e.setCatalog(acme("main", both))
	lock := e.read(e.lock())

	var out bytes.Buffer
	in := readerFunc(func(p []byte) (int, error) {
		e.write(e.skill(), "edited\n")
		return copy(p, "y\n"), nil
	})
	err := run(context.Background(), []string{"sync"}, in, true, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "nothing was changed: review: changed while skilt was running") {
		t.Fatalf("got %v", err)
	}
	contains(t, e.read(e.skill()), "edited")
	contains(t, e.read(e.installed("again")), "one") // It comes first in the plan.
	if e.read(e.lock()) != lock {
		t.Fatal("the lock changed")
	}
}

type readerFunc func([]byte) (int, error)

func (f readerFunc) Read(p []byte) (int, error) { return f(p) }

func TestSyncUnmanagedDirectory(t *testing.T) {
	e := newEnv(t)
	e.write(e.skill(), "from gh skill\n")
	contains(t, e.ok("", "status"), "unmanaged")
	e.fails("needs confirmation", "", "sync")
	e.ok("n\n", "sync")
	e.linked("review", "")
	e.ok("y\n", "sync")
	contains(t, e.ok("", "status"), "ok")
	e.linked("review", reviewLink)
}

func TestSyncRemovesDroppedSkills(t *testing.T) {
	e := newEnv(t)
	e.ok("y\n", "sync")
	other := filepath.Join(e.home, ".agents/skills/other/SKILL.md")
	e.write(other, "not skilt's\n")
	e.setCatalog("")
	contains(t, e.ok("", "status"), "not in the catalog")
	e.fails("needs confirmation", "", "sync")
	e.ok("n\n", "sync")
	e.read(e.skill())
	contains(t, e.ok("y\n", "sync"), "unlock https://github.com/acme/skills\nremove review\n")
	if _, err := os.Stat(filepath.Dir(e.skill())); !os.IsNotExist(err) {
		t.Fatalf("still installed: %v", err)
	}
	e.read(other)
	if got := e.read(e.lock()); got != "{}\n" {
		t.Fatalf("got lock %q", got)
	}
	if out := e.ok("", "status"); out != "" {
		t.Fatalf("got status %q", out)
	}
}

func TestSyncNeverTouchesSymlinks(t *testing.T) {
	e := newEnv(t)
	authored := filepath.Join(e.home, "authored")
	e.write(filepath.Join(authored, "SKILL.md"), "authored\n")
	link := filepath.Dir(e.skill())
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(authored, link); err != nil {
		t.Fatal(err)
	}
	e.fails("blocked", "", "sync", "--force")
	e.linked("review", "")
	contains(t, e.read(e.skill()), "authored")
	if _, err := os.Readlink(link); err != nil {
		t.Fatal(err)
	}
}

func TestSyncRefusesSymlinkedDestination(t *testing.T) {
	e := newEnv(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(e.home, ".agents")); err != nil {
		t.Fatal(err)
	}
	e.fails("must be a real directory", "", "sync", "--force")
}

func TestSyncRejectsUnsafeUpstream(t *testing.T) {
	e := newEnv(t)
	if err := os.Symlink("/etc/hosts", filepath.Join(e.upstream, "skills/review/hosts")); err != nil {
		t.Fatal(err)
	}
	e.release("two", "v2.0.0")
	e.fails("symlink", "", "sync")
	if _, err := os.Stat(e.lock()); !os.IsNotExist(err) {
		t.Fatal("a failed sync wrote the lock")
	}
}

// snapshot identifies every file and link in the home and catalog directories.
func (e *env) snapshot() string {
	e.t.Helper()
	var digests string
	for _, dir := range []string{e.home, e.catalog} {
		files, err := render.Read(dir)
		if err != nil {
			e.t.Fatal(err)
		}
		digests += render.Digest(files)
	}
	return digests
}

func asksOnce(t *testing.T, out string) {
	t.Helper()
	if strings.Count(out, "[y/N]") != 1 {
		t.Fatalf("want one question, got %q", out)
	}
}

func TestSyncPromptsOnStderr(t *testing.T) {
	e := newEnv(t)
	before := e.snapshot()
	var stdout, stderr bytes.Buffer
	if err := run(context.Background(), []string{"sync"}, strings.NewReader("n\n"), true, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got := stderr.String(); got != "Apply these changes? [y/N] " {
		t.Errorf("stderr = %q", got)
	}
	contains(t, stdout.String(), "install review\n")
	contains(t, stdout.String(), "Nothing was changed.")
	if strings.Contains(stdout.String(), "Apply these changes?") {
		t.Errorf("question in redirected plan: %q", stdout.String())
	}
	if e.snapshot() != before {
		t.Fatal("declining wrote something")
	}
}

func TestSyncShowsOnePlanAndAsksOnce(t *testing.T) {
	e := newEnv(t)
	both := review + `, "again": "skills/review"`
	e.setCatalog(acme("", both+`, "gone": "skills/review"`))
	first := e.git("rev-parse", "HEAD")

	// A first install is asked about too.
	before := e.snapshot()
	out := e.ok("n\n", "sync")
	asksOnce(t, out)
	contains(t, out, "Nothing was changed.")
	if e.snapshot() != before {
		t.Fatal("declining wrote something")
	}
	contains(t, e.ok("y\n", "sync"), "lock https://github.com/acme/skills at "+first[:12]+" (HEAD)\ninstall again\ninstall gone\ninstall review\n")

	second := e.release("two", "")
	e.setCatalog(acme("main", both+`, "mine": "skills/review", "new": "skills/review"`))
	e.write(e.skill(), "edited\n")
	e.write(e.installed("mine"), "by hand\n")
	plan := "lock https://github.com/acme/skills at " + second[:12] + " (refs/heads/main), was at " + first[:12] + "\n" +
		"update again\n" +
		"update mine (replaces a directory skilt did not install)\n" +
		"install new\n" +
		"update review (discards local edits)\n" +
		"remove gone\n" +
		"unlink gone\nlink mine\nlink new\n"

	before = e.snapshot()
	out = e.ok("y\n", "sync", "--dry-run")
	contains(t, out, plan)
	if strings.Contains(out, "[y/N]") {
		t.Fatalf("a dry run asked: %q", out)
	}
	e.fails("needs confirmation", "", "sync")
	out = e.ok("n\n", "sync")
	asksOnce(t, out)
	contains(t, out, "-one\n+two")
	contains(t, out, plan+"Apply these changes? [y/N] Nothing was changed.\n")
	if e.snapshot() != before {
		t.Fatal("something was written without a yes")
	}

	asksOnce(t, e.ok("y\n", "sync"))
	contains(t, e.read(e.skill()), "two")
	contains(t, e.read(e.installed("mine")), "two")
	if status := e.ok("", "status"); strings.Count(status, "ok") != 4 || strings.Contains(status, "gone") {
		t.Fatalf("got status %q", status)
	}
}

func TestSyncAsksOnlyWhenTheLockOrASkillWouldChange(t *testing.T) {
	e := newEnv(t)
	e.ok("y\n", "sync")

	// A lost link and a lost state file are restored without a question.
	state := filepath.Join(e.home, ".agents/skills/.skilt-state.json")
	want := e.read(state)
	for _, name := range []string{state, e.claude("review")} {
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
	}
	e.ok("", "sync")
	e.linked("review", reviewLink)
	if got := e.read(state); got != want {
		t.Fatalf("got state %q, want %q", got, want)
	}

	// A new ref at the same commit changes only the lockfile.
	e.setCatalog(acme("main", review))
	before := e.snapshot()
	e.fails("needs confirmation", "", "sync")
	e.ok("n\n", "sync")
	if e.snapshot() != before {
		t.Fatal("something was written without a yes")
	}
	contains(t, e.ok("y\n", "sync"), "lock https://github.com/acme/skills at "+e.git("rev-parse", "HEAD")[:12]+" (refs/heads/main)\nApply")
	if got := e.locked()["https://github.com/acme/skills"].Ref; got != "main" {
		t.Fatalf("got ref %q", got)
	}
}

func TestUpgrade(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.upstream, "skills/other/SKILL.md"), "---\nname: other\n---\n")
	first := e.release("one and a half", "")
	e.git("clone", "-q", "--bare", ".", "../other.git")
	second := `, "https://github.com/acme/other": {"skills": {"third": "skills/review"}}`
	both := review + `, "other": "skills/other"`
	e.setCatalog(acme("", both+`, "gone": "skills/other"`) + second)
	e.ok("y\n", "sync")

	latest := e.release("two", "")
	e.git("push", "-q", "../other.git", "main")
	e.setCatalog(acme("", both) + second)
	if err := os.RemoveAll(filepath.Dir(e.installed("third"))); err != nil {
		t.Fatal(err)
	}
	unchanged, err := os.Stat(filepath.Dir(e.installed("other")))
	if err != nil {
		t.Fatal(err)
	}

	before := e.snapshot()
	plan := "lock https://github.com/acme/skills at " + latest[:12] + " (HEAD), was at " + first[:12] + "\nupdate review\n"
	contains(t, e.ok("", "upgrade", "--dry-run", "https://github.com/acme/skills"), plan)
	e.fails("needs confirmation", "", "upgrade", "https://github.com/acme/skills")
	out := e.ok("n\n", "upgrade", "https://github.com/acme/skills")
	asksOnce(t, out)
	contains(t, out, "--- installed/review/SKILL.md")
	contains(t, out, "-one and a half\n+two\n")
	if e.snapshot() != before {
		t.Fatal("something was written without a yes")
	}

	// Neither another repository nor a skill that left the catalog is touched.
	e.ok("y\n", "upgrade", "https://github.com/acme/skills")
	contains(t, e.read(e.skill()), "two")
	lock := e.locked()
	if got := lock["https://github.com/acme/skills"]; got.Commit != latest || len(got.Skills) != 2 {
		t.Fatalf("got lock %+v", got)
	}
	if got := lock["https://github.com/acme/other"].Commit; got != first {
		t.Fatalf("https://github.com/acme/other moved to %s", got)
	}
	e.read(e.installed("gone"))
	if _, err := os.Stat(e.installed("third")); !os.IsNotExist(err) {
		t.Fatalf("installed a skill of another repository: %v", err)
	}
	if now, err := os.Stat(filepath.Dir(e.installed("other"))); err != nil || !os.SameFile(unchanged, now) {
		t.Fatalf("rewrote a skill whose content did not change: %v", err)
	}
	contains(t, e.read(filepath.Join(e.home, ".agents/skills/.skilt-state.json")), latest)

	// Without the skill installed, the diff is against the locked content.
	out = e.ok("", "upgrade", "--dry-run", "--all")
	contains(t, out, "--- locked/third/SKILL.md")
	contains(t, out, "lock https://github.com/acme/other at "+latest[:12])
	e.ok("", "upgrade", "--force", "--all")
	contains(t, e.read(e.installed("third")), "two")
	before = e.snapshot()
	contains(t, e.ok("", "upgrade", "--all"), "Everything is in sync.")
	if e.snapshot() != before {
		t.Fatal("an upgrade with nothing to do wrote something")
	}

	e.release("three", "")
	e.write(e.skill(), "mine\n")
	out = e.ok("n\n", "upgrade", "https://github.com/acme/skills")
	contains(t, out, "update review (discards local edits)")
	contains(t, e.read(e.skill()), "mine")

	// Without names, Sync would remove everything.
	e.setCatalog("")
	e.ok("", "upgrade", "--force", "--all")
	e.read(e.skill())
}

func TestUpgradeFollowsRef(t *testing.T) {
	e := newEnv(t)
	first := e.git("rev-parse", "HEAD")
	e.git("branch", "stable")
	for _, ref := range []string{"v1.0.0", first, "stable"} {
		e.setCatalog(acme(ref, review))
		e.ok("", "sync", "--force")
		latest := e.release("after "+ref, "")
		contains(t, e.ok("", "upgrade", "--all"), "Everything is in sync.")
		if ref == "stable" {
			e.git("branch", "-f", "stable")
			e.ok("", "upgrade", "--force", "--all")
			first = latest
		}
		if got := e.locked()["https://github.com/acme/skills"].Commit; got != first {
			t.Fatalf("ref %s: locked %s, want %s", ref, got, first)
		}
	}
}

func TestUpgradeNeedsALockedRepository(t *testing.T) {
	e := newEnv(t)
	e.fails(`"https://github.com/acme/nope" is not in the catalog`, "", "upgrade", "https://github.com/acme/nope")
	e.fails("https://github.com/acme/skills is not locked; run skilt sync first", "", "upgrade", "https://github.com/acme/skills")
	e.fails("https://github.com/acme/skills is not locked; run skilt sync first", "", "upgrade", "--all")
}

func TestUpgradeErrorsWriteNothing(t *testing.T) {
	e := newEnv(t)
	e.setCatalog(acme("", review+`, "again": "skills/review"`))
	e.write(e.patchFile(), "--- a/SKILL.md\n+++ b/SKILL.md\n@@ -4 +4 @@\n-one\n+patched\n")
	e.ok("y\n", "sync")
	latest := e.release("two", "")

	before := e.snapshot()
	want := "review: https://github.com/acme/skills at " + latest + ": the patch does not apply"
	e.fails(want, "", "upgrade", "--force", "--all")
	e.fails(want, "", "diff", "--upstream", "review")
	if e.snapshot() != before {
		t.Fatal("a failed upgrade wrote something")
	}

	if err := os.Remove(e.patchFile()); err != nil {
		t.Fatal(err)
	}
	e.ok("", "sync", "--force")
	e.git("mv", "skills/review", "skills/moved")
	e.git("commit", "-q", "-m", "move")
	before = e.snapshot()
	_, err := e.run("", "upgrade", "--force", "--all")
	moved := `again: https://github.com/acme/skills has no "skills/review" at ` + e.git("rev-parse", "HEAD")
	// The commit is the latest already, so there is no upgrade to suggest.
	if err == nil || err.Error() != moved {
		t.Fatalf("got %v, want %q", err, moved)
	}
	if e.snapshot() != before {
		t.Fatal("a failed upgrade wrote something")
	}
}

func TestDiffUpstream(t *testing.T) {
	e := newEnv(t)
	e.write(e.patchFile(), "--- a/SKILL.md\n+++ b/SKILL.md\n@@ -4 +4,2 @@\n one\n+patched\n")
	e.ok("y\n", "sync")
	if out := e.ok("", "diff", "--upstream", "review"); out != "" {
		t.Fatalf("got diff %q", out)
	}
	e.release("zero\none", "")
	e.write(e.skill(), "mine\n")
	before := e.snapshot()
	out := e.ok("", "diff", "--upstream", "review")
	contains(t, out, "--- locked/review/SKILL.md\n+++ latest/review/SKILL.md\n")
	contains(t, out, "+zero\n one\n patched\n")
	if strings.Contains(out, "mine") || e.snapshot() != before {
		t.Fatalf("read or wrote the installed skill: %q", out)
	}
}

// main alone picks the stream and the exit status, so run it as a process.
func TestHelpAndUsageErrors(t *testing.T) {
	newEnv(t)
	t.Setenv("SKILT_TEST_MAIN", "1")
	for _, tc := range []struct {
		args   string
		status int
		want   []string
	}{
		{"help", 0, []string{"\n  status  Compare", "\n  sync    Make", "\n  upgrade Move", "\n  diff    Show", "\n  doctor  Report"}},
		{"status -h", 0, []string{"skilt status [flags]\n", "-catalog DIR\n"}},
		{"sync -h", 0, []string{"skilt sync [flags] [NAME...]\n", "-catalog DIR\n", "-dry-run\n    \tshow what would change", "-force\n    \tdo not ask"}},
		{"upgrade -h", 0, []string{"skilt upgrade [flags] REPOSITORY...|--all\n", "-all\n", "-catalog DIR\n", "-dry-run\n", "-force\n"}},
		{"diff --help", 0, []string{"skilt diff [flags] NAME\n", "-catalog DIR\n", "-upstream\n"}},
		{"doctor -h", 0, []string{"skilt doctor [flags]\n", "-catalog DIR\n"}},
		{"", 2, []string{"missing command", "Commands:"}},
		{"nope", 2, []string{`unknown command "nope"`, "Commands:"}},
		{"sync --nope", 2, []string{"not defined: -nope"}},
		{"sync review --dry-run", 2, []string{"flags must come before names: --dry-run"}},
		{"status review", 2, []string{"status takes no names"}},
		{"diff", 2, []string{"diff takes one name"}},
		{"upgrade", 2, []string{"upgrade takes repositories or --all"}},
		{"upgrade --all https://github.com/acme/skills", 2, []string{"upgrade takes repositories or --all"}},
		{"doctor review", 2, []string{"doctor takes no names"}},
		{"diff review", 1, []string{"run skilt sync first"}},
		{"doctor", 1, []string{"run skilt sync first"}},
	} {
		cmd := exec.Command(os.Args[0], strings.Fields(tc.args)...)
		var stdout, stderr strings.Builder
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); cmd.ProcessState == nil {
			t.Fatal(err)
		}
		used, unused := &stdout, &stderr
		if tc.status != 0 {
			used, unused = &stderr, &stdout
		}
		if status := cmd.ProcessState.ExitCode(); status != tc.status || unused.Len() != 0 {
			t.Fatalf("skilt %s: status %d, want %d\nstdout: %s\nstderr: %s", tc.args, status, tc.status, &stdout, &stderr)
		}
		for _, want := range tc.want {
			contains(t, used.String(), want)
		}
	}
}

func TestInvalidInput(t *testing.T) {
	e := newEnv(t)
	e.fails("not in the catalog", "", "sync", "nope")
	e.fails("unknown command", "", "nope")
	e.fails("unknown command", "", "patch", "review")
	e.fails("invalid usage", "", "status", "--force")
	for _, tc := range []struct{ repos, want string }{
		{acme("", `"../x": "a"`), "invalid skill name"},
		{`"--upload-pack=x/y": {"skills": {"x": "a"}}`, "invalid repository"},
		{`"acme/skills": {"skills": {}}`, `invalid repository "acme/skills" (want https://github.com/OWNER/REPO)`},
		{`"https://github.com/acme/skills.git": {"skills": {}}`, "invalid repository"},
		{`"https://example.com/acme/skills": {"skills": {}}`, "invalid repository"},
		{acme("", `"x": "../a"`), "invalid path"},
		{acme("-x", `"x": "a"`), "invalid ref"},
		{`"https://github.com/acme/skills": {"skills": {}, "extra": 1}`, "unknown object member"},
		{acme("", review) + ", " + acme("", `"again": "skills/review"`), `duplicate object member name "https://github.com/acme/skills"`},
		{`"https://github.com/acme/skills": {"ref": "main"}`, `https://github.com/acme/skills: missing "skills"`},
		{acme("", review) + `, "https://github.com/acme/other": {"skills": {"review": "a"}}`, "review is listed under both https://github.com/acme/other and https://github.com/acme/skills"},
		{acme("", `"review": "gone"`), "has no"},
		{acme("gone", review), "no tag or branch"},
	} {
		e.setCatalog(tc.repos)
		e.fails(tc.want, "", "sync")
	}
	e.write(filepath.Join(e.catalog, "catalog.json"), `null`)
	e.fails("want a JSON object", "", "sync", "--force")
}

func (e *env) patchFile() string { return filepath.Join(e.catalog, "patches/review.patch") }

// patch saves what edit does to the upstream skill as its patch file, and then
// undoes it upstream.
func (e *env) patch(edit func(dir string)) {
	e.t.Helper()
	edit(filepath.Join(e.upstream, "skills/review"))
	if err := os.MkdirAll(filepath.Dir(e.patchFile()), 0o755); err != nil {
		e.t.Fatal(err)
	}
	// Force, so that a patch can add files that Git ignores.
	e.git("add", "--all", "--force")
	e.git("diff", "--cached", "--binary", "--relative=skills/review", "--output="+e.patchFile())
	e.git("reset", "-q", "--hard")
}

func TestPatch(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.upstream, "skills/review/old.md"), "old\n")
	first := e.release("one\ntwo\nthree", "v1.0.1")
	e.ok("y\n", "sync")

	// Change, add (executable, binary, and ignored by Git) and delete files.
	e.patch(func(dir string) {
		e.write(filepath.Join(dir, "SKILL.md"), "---\nname: review\n---\none\nTWO \nthree\n")
		e.write(filepath.Join(dir, "scripts/run.sh"), "#!/bin/sh\n")
		if err := os.Chmod(filepath.Join(dir, "scripts/run.sh"), 0o755); err != nil {
			t.Fatal(err)
		}
		e.write(filepath.Join(dir, "logo.bin"), "\x00\x01\xff")
		e.write(filepath.Join(dir, ".gitignore"), "logo.bin\n")
		if err := os.Remove(filepath.Join(dir, "old.md")); err != nil {
			t.Fatal(err)
		}
	})
	e.release("new upstream", "v2.0.0")
	contains(t, e.ok("", "status"), "patch changed")
	e.fails("patch of review changed", "", "diff", "review")

	contains(t, e.ok("y\n", "sync"), "+TWO")
	installed := filepath.Dir(e.skill())
	contains(t, e.read(e.skill()), "TWO \n")
	if got := e.read(filepath.Join(installed, "logo.bin")); got != "\x00\x01\xff" {
		t.Fatalf("got %q", got)
	}
	info, err := os.Stat(filepath.Join(installed, "scripts/run.sh"))
	if err != nil || info.Mode()&0o100 == 0 {
		t.Fatalf("not executable: %v %v", info, err)
	}
	if _, err := os.Stat(filepath.Join(installed, "old.md")); !os.IsNotExist(err) {
		t.Fatalf("old.md is installed: %v", err)
	}
	contains(t, e.ok("", "status"), "ok")
	contains(t, e.read(e.lock()), first) // A patch does not move the commit.
	contains(t, e.read(e.lock()), `"patch": "sha256:`)

	// A changed patch applies to upstream, not to the installed skill.
	e.write(e.patchFile(), "--- a/SKILL.md\n+++ b/SKILL.md\n@@ -4,3 +4,3 @@\n one\n-two\n+THREE\n three\n")
	contains(t, e.ok("", "status"), "patch changed")
	e.ok("y\n", "sync")
	contains(t, e.read(e.skill()), "one\nTHREE\nthree\n")
	contains(t, e.read(filepath.Join(installed, "old.md")), "old")

	// Without a patch, sync goes back to upstream at the same commit.
	if err := os.RemoveAll(filepath.Join(e.catalog, "patches")); err != nil {
		t.Fatal(err)
	}
	e.ok("y\n", "sync")
	contains(t, e.read(e.skill()), "two")
	contains(t, e.read(filepath.Join(installed, "old.md")), "old")
	contains(t, e.read(e.lock()), first)
}

func TestPatchThatDoesNotApply(t *testing.T) {
	e := newEnv(t)
	e.ok("y\n", "sync")
	lock := e.read(e.lock())
	e.write(e.patchFile(), "--- a/SKILL.md\n+++ b/SKILL.md\n@@ -4 +4 @@\n-other\n+mine\n")
	e.fails("review: https://github.com/acme/skills at "+e.git("rev-parse", "HEAD")+": the patch does not apply", "", "sync", "--force")
	contains(t, e.read(e.skill()), "one")
	if e.read(e.lock()) != lock {
		t.Fatal("the lock changed")
	}
}

func TestPatchDirectoryIsStrict(t *testing.T) {
	e := newEnv(t)
	for file, want := range map[string]string{
		"patches/review/0001-x.patch": "patches/review: want one patch file per skill",
		"patches/review.diff":         "patches/review.diff: want one patch file per skill",
		"patches/other.patch":         `no skill named "other"`,
	} {
		e.write(filepath.Join(e.catalog, file), "x")
		e.fails(want, "", "status")
		if err := os.RemoveAll(filepath.Join(e.catalog, "patches")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRename(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.upstream, "skills/review/SKILL.md"), "---\r\ndescription: d\r\nname: \"review\"\r\n---\r\nname: body\r\n")
	e.git("commit", "-qam", "crlf")
	e.setCatalog(acme("", `"my-review": "skills/review"`))
	e.ok("y\n", "sync")
	got := e.read(e.installed("my-review"))
	if want := "---\r\ndescription: d\r\nname: my-review\r\n---\r\nname: body\r\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	contains(t, e.ok("", "status"), "ok")
}

func TestDiffShowsLocalEdits(t *testing.T) {
	e := newEnv(t)
	e.fails("run skilt sync first", "", "diff", "review")
	e.ok("y\n", "sync")
	if out := e.ok("", "diff", "review"); out != "" {
		t.Fatalf("got %q", out)
	}
	e.write(e.skill(), "---\nname: review\n---\nmine\n")
	out := e.ok("", "diff", "review")
	contains(t, out, "--- locked/review/SKILL.md")
	contains(t, out, "-one\n+mine")
}

func TestUpstreamDSStoreIsIgnored(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.upstream, "skills/review/.DS_Store"), "junk")
	e.release("two", "v2.0.0")
	e.ok("y\n", "sync")
	contains(t, e.ok("", "status"), "ok")
}

func TestSyncLinksSkillsForClaude(t *testing.T) {
	e := newEnv(t)
	out := e.ok("", "sync", "--dry-run")
	contains(t, out, "link review")
	e.linked("review", "")

	contains(t, e.ok("y\n", "sync"), "done: link review")
	e.linked("review", reviewLink)
	contains(t, e.read(filepath.Join(e.claude("review"), "SKILL.md")), "one")

	// A missing link is repaired although the skill is in sync.
	if err := os.Remove(e.claude("review")); err != nil {
		t.Fatal(err)
	}
	contains(t, e.ok("", "sync", "--dry-run"), "link review")
	e.linked("review", "")
	out = e.ok("", "sync", "review")
	contains(t, out, "done: link review")
	if strings.Contains(out, "Everything is in sync") {
		t.Fatalf("got %q", out)
	}
	e.linked("review", reviewLink)
	contains(t, e.ok("", "sync"), "Everything is in sync")

	// A declined removal keeps the link, an accepted one removes it.
	e.setCatalog("")
	contains(t, e.ok("", "sync", "--dry-run"), "unlink review")
	e.linked("review", reviewLink)
	e.ok("n\n", "sync")
	e.linked("review", reviewLink)
	contains(t, e.ok("y\n", "sync"), "done: unlink review")
	e.linked("review", "")
}

func TestSyncCleansDanglingLinks(t *testing.T) {
	e := newEnv(t)
	e.write(filepath.Join(e.home, "authored/SKILL.md"), "authored\n")
	e.symlink("../authored", filepath.Join(e.home, ".agents/skills/authored"))
	links := map[string]string{
		"gone":     "../../.agents/skills/gone",
		"absolute": filepath.Join(e.home, ".agents/skills/absolute"),
		"authored": "../../.agents/skills/authored",
		"direct":   "../../authored",
		"broken":   "../../nowhere",
	}
	for name, target := range links {
		e.symlink(target, e.claude(name))
	}
	e.write(e.claude("own/SKILL.md"), "own\n")

	// With names, sync leaves other links alone.
	e.ok("y\n", "sync", "review")
	e.linked("gone", links["gone"])

	contains(t, e.ok("", "sync", "--dry-run"), "unlink gone")
	e.linked("gone", links["gone"])
	e.ok("", "sync")
	e.linked("gone", "")
	e.linked("absolute", "")
	for _, name := range []string{"authored", "direct", "broken"} {
		e.linked(name, links[name])
	}
	e.read(e.claude("own/SKILL.md")) // A directory is left alone.
}

func TestSyncLeavesOccupiedLinksAlone(t *testing.T) {
	for kind, occupy := range map[string]func(e *env){
		"file":      func(e *env) { e.write(e.claude("review"), "mine") },
		"directory": func(e *env) { e.write(e.claude("review/SKILL.md"), "mine") },
		"link":      func(e *env) { e.symlink("../../elsewhere", e.claude("review")) },
	} {
		t.Run(kind, func(t *testing.T) {
			e := newEnv(t)
			occupy(e)
			before, err := os.Lstat(e.claude("review"))
			if err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{"sync", "--dry-run"}, {"sync", "--force"}, {"sync"}} {
				out := e.ok("", args...)
				contains(t, out, "skip link: "+e.claude("review"))
			}
			after, err := os.Lstat(e.claude("review"))
			if err != nil || !os.SameFile(before, after) {
				t.Fatalf("replaced: %v", err)
			}
		})
	}
}

func TestSyncRefusesSymlinkedClaudeDirectory(t *testing.T) {
	for _, dir := range []string{".claude", ".claude/skills"} {
		t.Run(dir, func(t *testing.T) {
			e := newEnv(t)
			target := t.TempDir()
			e.symlink(target, filepath.Join(e.home, dir))
			for _, args := range [][]string{{"sync", "--dry-run"}, {"sync", "--force"}} {
				contains(t, e.ok("", args...), "skip links: "+filepath.Join(e.home, dir))
			}
			e.read(e.skill())
			if entries, err := os.ReadDir(target); err != nil || len(entries) != 0 {
				t.Fatalf("wrote through the link: %v %v", entries, err)
			}
		})
	}
}

// addSkill adds an upstream skill in skills/dir, to be committed by release.
func (e *env) addSkill(dir, name string) {
	e.write(filepath.Join(e.upstream, "skills", dir, "SKILL.md"), "---\nname: "+name+"\n---\n")
}

func TestDoctor(t *testing.T) {
	e := newEnv(t)
	e.git("clone", "-q", "--bare", ".", "../other.git")
	// The names that doctor looks for are in the frontmatter, not the paths.
	e.addSkill("a", "interview") // Not in the catalog.
	e.addSkill("b", "grilling")  // Installed as grill.
	e.addSkill("c", "docs")      // Installed as docs.
	e.addSkill("d", "plan")      // Its name installs a skill of https://github.com/acme/other.
	e.addSkill("e", "tdd")       // Both of the above.
	e.write(filepath.Join(e.upstream, "skills/nameless/SKILL.md"), "no frontmatter\n")
	e.symlink("skills", filepath.Join(e.upstream, "elsewhere"))
	e.write(filepath.Join(e.upstream, "skills/review/notes.md"), "tdd\r\n\ninterview, (interview)\n")
	e.write(filepath.Join(e.upstream, "skills/review/image.bin"), "interview\x00")
	e.release(`Use interview and grilling.
See docs, then /plan.
interviewer my-interview interview_2 2interview Interview interviewé`, "")
	e.setCatalog(acme("", review+`, "docs": "skills/c", "grill": "skills/b", "testing": "skills/e"`) +
		`, "https://github.com/acme/other": {"skills": {"plan": "skills/review", "tdd": "skills/review"}}`)

	e.fails("is not locked; run skilt sync first", "", "doctor")
	if _, err := os.Stat(e.lock()); !os.IsNotExist(err) {
		t.Fatalf("wrote the lock: %v", err)
	}

	if out := e.ok("y\n", "sync"); strings.Contains(out, "is not in the catalog") {
		t.Fatalf("sync ran doctor: %q", out)
	}
	lock := e.read(e.lock())
	// Doctor neither reads nor writes what is installed.
	if err := os.RemoveAll(e.home); err != nil {
		t.Fatal(err)
	}
	doctor := func(want string) {
		t.Helper()
		if got := e.ok("", "doctor"); got != want {
			t.Fatalf("got:\n%swant:\n%s", got, want)
		}
		if _, err := os.Stat(e.home); !os.IsNotExist(err) {
			t.Fatalf("wrote to HOME: %v", err)
		}
		if e.read(e.lock()) != lock {
			t.Fatal("the lock changed")
		}
	}
	const notes = `review: notes.md:1: "tdd" is installed as "testing"; that name is a skill from https://github.com/acme/other
review: notes.md:3: "interview" is not in the catalog
`
	doctor(`review: SKILL.md:4: "grilling" is installed as "grill"
review: SKILL.md:4: "interview" is not in the catalog
review: SKILL.md:5: "plan" is not in the catalog; that name is a skill from https://github.com/acme/other
` + notes)

	// A patch fixes the references before the next sync, and moves the lines.
	e.patch(func(dir string) {
		e.write(filepath.Join(dir, "SKILL.md"), "---\nname: review\n---\nAsk questions.\nUse grill.\nSee docs, then plan the work.\n")
	})
	doctor(`review: SKILL.md:6: "plan" is not in the catalog; that name is a skill from https://github.com/acme/other
` + notes)

	e.setCatalog(acme("", review))
	e.patch(func(dir string) {
		e.write(filepath.Join(dir, "SKILL.md"), "---\nname: review\n---\nAsk questions.\n")
		e.write(filepath.Join(dir, "notes.md"), "Nothing.\n")
	})
	doctor("No broken references found.\n")

	e.setCatalog(acme("main", review))
	e.fails("https://github.com/acme/skills is not locked; run skilt sync first", "", "doctor")

	// Failing to check is an error.
	e.setCatalog(acme("", review))
	if err := os.Rename(e.upstream, e.upstream+".gone"); err != nil {
		t.Fatal(err)
	}
	e.fails("https://github.com/acme/skills: git: ", "", "doctor")
}
