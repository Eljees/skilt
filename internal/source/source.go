// Package source reads skills from upstream Git repositories.
package source

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/victorlacorte/skilt/internal/git"
	"github.com/victorlacorte/skilt/internal/render"
)

var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// Client fetches repositories into a temporary directory. Close removes it.
type Client struct {
	tmp   string
	repos map[string]string
}

func NewClient() *Client {
	return &Client{repos: map[string]string{}}
}

func (c *Client) Close() error {
	if c.tmp == "" {
		return nil
	}
	return os.RemoveAll(c.tmp)
}

func remoteURL(repository string) string { return "https://github.com/" + repository + ".git" }

// Resolve turns ref into a commit. An empty ref means the HEAD of the default
// branch. The returned name is empty when ref is already a commit.
func (c *Client) Resolve(ctx context.Context, repository, ref string) (name, commit string, err error) {
	if fullCommit.MatchString(ref) {
		return "", ref, nil
	}
	refs, err := listRefs(ctx, repository)
	if err != nil {
		return "", "", err
	}
	if ref == "" {
		if refs["HEAD"] == "" {
			return "", "", fmt.Errorf("%s has no default branch", repository)
		}
		return "HEAD", refs["HEAD"], nil
	}
	if commit := refs[ref]; commit != "" && strings.HasPrefix(ref, "refs/") {
		return ref, commit, nil
	}
	tag, branch := "refs/tags/"+ref, "refs/heads/"+ref
	switch {
	case refs[tag] != "" && refs[branch] != "":
		return "", "", fmt.Errorf("%s: %q is both a tag and a branch; use %s or %s", repository, ref, tag, branch)
	case refs[tag] != "":
		return tag, refs[tag], nil
	case refs[branch] != "":
		return branch, refs[branch], nil
	}
	return "", "", fmt.Errorf("%s: no tag or branch named %q (commits need all 40 characters)", repository, ref)
}

// listRefs maps ref names to commits, following annotated tags.
func listRefs(ctx context.Context, repository string) (map[string]string, error) {
	out, err := git.Run(ctx, "", "ls-remote", remoteURL(repository), "HEAD", "refs/heads/*", "refs/tags/*")
	if err != nil {
		return nil, err
	}
	refs := map[string]string{}
	for line := range strings.Lines(string(out)) {
		oid, name, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok {
			continue
		}
		// Git lists the peeled "^{}" line right after its tag, so it wins.
		refs[strings.TrimSuffix(name, "^{}")] = oid
	}
	return refs, nil
}

// NoPathError reports that a repository has nothing at a path.
type NoPathError struct{ Repository, Path, Commit string }

func (e NoPathError) Error() string {
	return fmt.Sprintf("%s has no %q at %s", e.Repository, e.Path, e.Commit)
}

// Read returns the files under dir at commit.
func (c *Client) Read(ctx context.Context, repository, commit, dir string) ([]render.File, error) {
	repo, err := c.fetch(ctx, repository, commit)
	if err != nil {
		return nil, err
	}
	spec := commit + "^{tree}"
	if dir != "." {
		spec = commit + ":" + dir
	}
	out, err := git.Run(ctx, repo, "rev-parse", "--verify", "--quiet", "--end-of-options", spec)
	if err != nil {
		return nil, NoPathError{Repository: repository, Path: dir, Commit: commit}
	}
	entries, err := list(ctx, repo, strings.TrimSpace(string(out)))
	if err != nil {
		return nil, fmt.Errorf("%s: %q is not a directory: %w", repository, dir, err)
	}
	var files []render.File
	for _, e := range entries {
		if e.kind == "" {
			return nil, fmt.Errorf("%s: %q is a symlink or submodule, which is not supported", repository, e.path)
		}
		f := render.File{Path: e.path, Kind: e.kind}
		if f.Data, err = git.Run(ctx, repo, "cat-file", "blob", e.oid); err != nil {
			return nil, err
		}
		files = append(files, f)
	}
	return files, nil
}

// Manifests returns every SKILL.md at commit, by the path of its directory. It
// reads no other file, and skips a SKILL.md that is a symlink.
func (c *Client) Manifests(ctx context.Context, repository, commit string) (map[string][]byte, error) {
	repo, err := c.fetch(ctx, repository, commit)
	if err != nil {
		return nil, err
	}
	entries, err := list(ctx, repo, commit)
	if err != nil {
		return nil, err
	}
	manifests := map[string][]byte{}
	for _, e := range entries {
		if e.kind == "" || path.Base(e.path) != "SKILL.md" {
			continue
		}
		data, err := git.Run(ctx, repo, "cat-file", "blob", e.oid)
		if err != nil {
			return nil, err
		}
		manifests[path.Dir(e.path)] = data
	}
	return manifests, nil
}

type entry struct {
	path, oid string
	kind      render.Kind // Empty for a symlink or a submodule.
}

// list returns everything but the directories under treeish.
func list(ctx context.Context, repo, treeish string) ([]entry, error) {
	out, err := git.Run(ctx, repo, "ls-tree", "-r", "-z", treeish)
	if err != nil {
		return nil, err
	}
	var entries []entry
	for line := range strings.SplitSeq(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		meta, name, ok := strings.Cut(line, "\t")
		fields := strings.Fields(meta)
		if !ok || len(fields) != 3 {
			return nil, fmt.Errorf("unexpected git ls-tree output %q", line)
		}
		e := entry{path: name, oid: fields[2]}
		switch fields[0] {
		case "100644":
			e.kind = render.Regular
		case "100755":
			e.kind = render.Executable
		}
		entries = append(entries, e)
	}
	return entries, nil
}

func (c *Client) fetch(ctx context.Context, repository, commit string) (string, error) {
	key := repository + "@" + commit
	if repo, ok := c.repos[key]; ok {
		return repo, nil
	}
	if c.tmp == "" {
		tmp, err := os.MkdirTemp("", "skilt-git-")
		if err != nil {
			return "", err
		}
		c.tmp = tmp
	}
	repo := filepath.Join(c.tmp, strconv.Itoa(len(c.repos)))
	if _, err := git.Run(ctx, "", "init", "--quiet", "--bare", repo); err != nil {
		return "", err
	}
	if _, err := git.Run(ctx, repo, "fetch", "--quiet", "--depth=1", "--no-tags", remoteURL(repository), commit); err != nil {
		return "", err
	}
	c.repos[key] = repo
	return repo, nil
}
