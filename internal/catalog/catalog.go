// Package catalog reads the hand-edited catalog and the lockfile next to it.
package catalog

import (
	"crypto/sha256"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	catalogFile = "catalog.json"
	lockFile    = "catalog.lock.json"
	patchDir    = "patches"
	patchExt    = ".patch"
	readme      = "https://github.com/victorlacorte/skilt#readme"
)

var (
	namePattern   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	repoPattern   = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*/[A-Za-z0-9_][A-Za-z0-9_.-]*$`)
	refPattern    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_./@+-]*$`)
	oidPattern    = regexp.MustCompile(`^[0-9a-f]{40}$`)
	digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// Source says where a skill comes from.
type Source struct {
	Repository string
	Path       string
	Ref        string // Of the repository.
}

// repository is an entry of the catalog file.
type repository struct {
	Ref    string            `json:"ref,omitempty"`
	Skills map[string]string `json:"skills"` // Installed name to upstream path.
}

// Lock is the lockfile. It maps each repository to the one commit that all of
// its skills come from.
type Lock map[string]LockedRepository

// LockedRepository is a repository's ref resolved to a commit.
type LockedRepository struct {
	Ref         string                 `json:"ref,omitempty"`
	ResolvedRef string                 `json:"resolvedRef,omitempty"`
	Commit      string                 `json:"commit"`
	Skills      map[string]LockedSkill `json:"skills"`
}

// LockedSkill is a skill's path, patch and digest at its repository's commit.
type LockedSkill struct {
	Path   string `json:"path"`
	Patch  string `json:"patch,omitempty"` // Digest of the patch file.
	Digest string `json:"digest"`          // Installed content, after the patch.
}

// Locked is what the lockfile says about one skill, with its repository's commit.
type Locked struct {
	Commit string
	LockedSkill
}

// Clone returns a copy that can be changed without changing l.
func (l Lock) Clone() Lock {
	clone := maps.Clone(l)
	for repo, r := range clone {
		r.Skills = maps.Clone(r.Skills)
		clone[repo] = r
	}
	return clone
}

// Catalog is a catalog directory loaded into memory.
type Catalog struct {
	Dir     string
	Skills  map[string]Source // By installed name.
	Patches map[string][]byte // By installed name, in `git apply` format.
	Lock    Lock
}

// Load reads and validates the catalog and, if present, its lockfile.
func Load(dir string) (*Catalog, error) {
	catalogPath := filepath.Join(dir, catalogFile)
	repos, err := readRepositories[repository](catalogPath)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("no catalog at %s; see %s", catalogPath, readme)
	}
	if err != nil {
		return nil, err
	}
	skills := map[string]Source{}
	for _, repo := range slices.Sorted(maps.Keys(repos)) {
		r := repos[repo]
		// A missing key must not look like a repository without skills: sync
		// would then offer to remove its installed skills.
		if r.Skills == nil {
			return nil, fmt.Errorf("%s: %s: missing \"skills\"", catalogPath, repo)
		}
		for _, name := range slices.Sorted(maps.Keys(r.Skills)) {
			if !ValidName(name) {
				return nil, fmt.Errorf("%s: invalid skill name %q", catalogPath, name)
			}
			if other, ok := skills[name]; ok {
				return nil, fmt.Errorf("%s: %s is listed under both %s and %s", catalogPath, name, other.Repository, repo)
			}
			s := Source{Repository: repo, Path: r.Skills[name], Ref: r.Ref}
			if err := s.validate(); err != nil {
				return nil, fmt.Errorf("%s: %s: %w", catalogPath, name, err)
			}
			skills[name] = s
		}
	}
	patches, err := loadPatches(filepath.Join(dir, patchDir), skills)
	if err != nil {
		return nil, err
	}
	lock, err := loadLock(filepath.Join(dir, lockFile))
	if err != nil {
		return nil, err
	}
	return &Catalog{Dir: dir, Skills: skills, Patches: patches, Lock: lock}, nil
}

func loadLock(name string) (Lock, error) {
	lock, err := readRepositories[LockedRepository](name)
	if errors.Is(err, fs.ErrNotExist) {
		return Lock{}, nil
	}
	// The lockfile is generated, so an unknown member comes from another version.
	if errors.Is(err, jsonv2.ErrUnknownName) {
		return nil, fmt.Errorf("%s: the file format changed; see %s", name, readme)
	}
	if err != nil {
		return nil, err
	}
	for repo, r := range lock {
		if !oidPattern.MatchString(r.Commit) || r.Skills == nil {
			return nil, fmt.Errorf("%s: %s: invalid commit or missing \"skills\"", name, repo)
		}
		for skill, s := range r.Skills {
			if !digestPattern.MatchString(s.Digest) {
				return nil, fmt.Errorf("%s: %s: invalid digest", name, skill)
			}
		}
	}
	return lock, nil
}

// readRepositories reads a file that maps repositories to T.
func readRepositories[T any](name string) (map[string]T, error) {
	var keys map[string]json.RawMessage
	if err := ReadJSON(name, &keys); err != nil {
		return nil, err
	}
	// Earlier formats had a version and listed the skills at the top level.
	if _, ok := keys["schemaVersion"]; ok {
		return nil, fmt.Errorf("%s: the file format changed; see %s", name, readme)
	}
	if keys == nil {
		return nil, fmt.Errorf("%s: want a JSON object", name)
	}
	var repos map[string]T
	if err := ReadJSON(name, &repos); err != nil {
		return nil, err
	}
	return repos, nil
}

// loadPatches reads the patch of each skill that has one. It rejects anything it
// does not recognize: a misnamed patch that was skipped would install the wrong
// content.
func loadPatches(root string, skills map[string]Source) (map[string][]byte, error) {
	patches := map[string][]byte{}
	entries, err := os.ReadDir(root)
	if errors.Is(err, fs.ErrNotExist) {
		return patches, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Name() == ".DS_Store" {
			continue
		}
		file := filepath.Join(root, e.Name())
		name, ok := strings.CutSuffix(e.Name(), patchExt)
		if !ok {
			return nil, fmt.Errorf("%s: want one patch file per skill, named like NAME%s; see %s", file, patchExt, readme)
		}
		if _, ok := skills[name]; !ok {
			return nil, fmt.Errorf("%s: no skill named %q in the catalog", file, name)
		}
		if patches[name], err = os.ReadFile(file); err != nil {
			return nil, err
		}
	}
	return patches, nil
}

// Names returns the catalog's skill names in order.
func (c *Catalog) Names() []string { return slices.Sorted(maps.Keys(c.Skills)) }

// Pinned returns what the lockfile says about name if it still has the
// catalog's source. Its commit is then still wanted, even if the patch changed.
func (c *Catalog) Pinned(name string) (Locked, bool) {
	s := c.Skills[name]
	r := c.Lock[s.Repository]
	l, ok := r.Skills[name]
	if !ok || r.Ref != s.Ref || l.Path != s.Path {
		return Locked{}, false
	}
	return Locked{Commit: r.Commit, LockedSkill: l}, true
}

// Current is like Pinned, but also requires the same patch.
func (c *Catalog) Current(name string) (Locked, bool) {
	l, ok := c.Pinned(name)
	if !ok || l.Patch != c.LockPatch(name) {
		return Locked{}, false
	}
	return l, true
}

// LockPatch returns the lockfile form of the catalog's patch for name, which is
// empty if there is none.
func (c *Catalog) LockPatch(name string) string {
	patch, ok := c.Patches[name]
	if !ok {
		return ""
	}
	return fmt.Sprintf("sha256:%x", sha256.Sum256(patch))
}

// SaveLock replaces the lockfile, or its target if the lockfile is a symlink.
func (c *Catalog) SaveLock(lock Lock) error {
	lockPath := filepath.Join(c.Dir, lockFile)
	target := lockPath
	// Write through a link, such as one made by stow, instead of replacing it.
	if info, err := os.Lstat(lockPath); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		if target, err = filepath.EvalSymlinks(lockPath); err != nil {
			return fmt.Errorf("%s: %w", lockPath, err)
		}
	}
	if err := WriteJSON(target, lock); err != nil {
		return err
	}
	c.Lock = lock
	return nil
}

// ValidName reports whether name is safe to use as a skill directory.
func ValidName(name string) bool { return len(name) <= 64 && namePattern.MatchString(name) }

func (s Source) validate() error {
	if !repoPattern.MatchString(s.Repository) {
		return fmt.Errorf("invalid repository %q (want owner/repo)", s.Repository)
	}
	if !fs.ValidPath(s.Path) || path.Clean(s.Path) != s.Path || strings.ContainsFunc(s.Path, func(r rune) bool { return r < ' ' || r == 0x7f }) {
		return fmt.Errorf("invalid path %q", s.Path)
	}
	if s.Ref != "" && !refPattern.MatchString(s.Ref) {
		return fmt.Errorf("invalid ref %q", s.Ref)
	}
	return nil
}

// ReadJSON decodes exactly one JSON value. It rejects unknown and duplicate
// members, so that nothing in a hand-edited file is silently ignored.
func ReadJSON(name string, v any) error {
	data, err := os.ReadFile(name)
	if err != nil {
		return err
	}
	if err := jsonv2.Unmarshal(data, v, jsonv2.RejectUnknownMembers(true)); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// WriteJSON atomically replaces name with indented JSON.
func WriteJSON(name string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(name), ".skilt-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(append(data, '\n'))
	if err = errors.Join(err, tmp.Chmod(0o644), tmp.Close()); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), name)
}
