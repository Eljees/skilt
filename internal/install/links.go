package install

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// linkPlan is what has to change in ~/.claude/skills. Claude Code reads that
// directory instead of ~/.agents/skills, so each skill skilt installs gets a
// relative link there.
type linkPlan struct {
	link, unlink []string // Names in ~/.claude/skills.
	skipped      []string // What is left alone, and why.
}

func (p linkPlan) empty() bool { return len(p.link)+len(p.unlink)+len(p.skipped) == 0 }

func (p linkPlan) print(out io.Writer) {
	for _, name := range p.unlink {
		fmt.Fprintf(out, "unlink %s\n", name)
	}
	for _, name := range p.link {
		fmt.Fprintf(out, "link %s\n", name)
	}
	for _, reason := range p.skipped {
		fmt.Fprintln(out, reason)
	}
}

// planLinks works out the links for names as they will be once adopt is recorded
// and changes are applied. prune also drops links to skills that are then gone.
func (d *Destination) planLinks(names, adopt []string, changes []change, prune bool) (linkPlan, error) {
	var p linkPlan
	bad, err := notRealDir(d.claude)
	if err != nil {
		return p, err
	}
	if bad != "" {
		p.skipped = []string{fmt.Sprintf("skip links: %s is a symlink or a file", bad)}
		return p, nil
	}
	planned := map[string]action{}
	for _, ch := range changes {
		planned[ch.name] = ch.action
	}

	if prune {
		entries, err := os.ReadDir(d.claude)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return p, err
		}
		for _, e := range entries {
			target, err := d.linkTarget(e.Name())
			if err != nil {
				return p, err
			}
			// Not a link, or one that leads elsewhere: not skilt's to remove.
			if target == "" || filepath.Dir(target) != d.root {
				continue
			}
			switch planned[filepath.Base(target)] {
			case remove:
				p.unlink = append(p.unlink, e.Name())
			case "":
				if _, err := os.Lstat(target); errors.Is(err, fs.ErrNotExist) {
					p.unlink = append(p.unlink, e.Name())
				} else if err != nil {
					return p, err
				}
			}
		}
	}

	for _, name := range names {
		_, managed := d.state.Skills[name]
		if !managed && planned[name] == "" && !slices.Contains(adopt, name) {
			continue
		}
		info, err := os.Lstat(d.path(name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return p, err
		}
		if err == nil && !info.IsDir() {
			continue // Blocked, so not skilt's.
		}
		target, err := d.linkTarget(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			p.link = append(p.link, name)
		case err != nil:
			return p, err
		case target != d.path(name):
			p.skipped = append(p.skipped, fmt.Sprintf("skip link: %s is not a link to %s", filepath.Join(d.claude, name), d.path(name)))
		}
	}
	return p, nil
}

// linkTarget returns the path that name in ~/.claude/skills links to, or nothing
// if it is a file or a directory.
func (d *Destination) linkTarget(name string) (string, error) {
	link := filepath.Join(d.claude, name)
	info, err := os.Lstat(link)
	if err != nil || info.Mode()&fs.ModeSymlink == 0 {
		return "", err
	}
	target, err := os.Readlink(link)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(d.claude, target)
	}
	return filepath.Clean(target), nil
}

func (d *Destination) applyLinks(p linkPlan, out io.Writer) error {
	for _, name := range p.unlink {
		if err := os.Remove(filepath.Join(d.claude, name)); err != nil {
			return err
		}
		fmt.Fprintf(out, "done: unlink %s\n", name)
	}
	if len(p.link) == 0 {
		return nil
	}
	if err := os.MkdirAll(d.claude, 0o755); err != nil {
		return err
	}
	for _, name := range p.link {
		// Relative to ~/.claude/skills, so the link still works if the home directory moves.
		target := filepath.Join("..", "..", ".agents", "skills", name)
		if err := os.Symlink(target, filepath.Join(d.claude, name)); err != nil {
			return err
		}
		fmt.Fprintf(out, "done: link %s\n", name)
	}
	return nil
}
