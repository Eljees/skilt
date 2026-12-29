package install

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/victorlacorte/skilt/internal/catalog"
	"github.com/victorlacorte/skilt/internal/render"
	"github.com/victorlacorte/skilt/internal/source"
)

// reference is an upstream skill name that does not lead to its skill.
type reference struct {
	name    string
	problem string
	pattern *regexp.Regexp
}

// Doctor reports where a catalog skill mentions another skill of its upstream
// repository by a name that does not lead to it. It reads upstream at the locked
// commits, and nothing that is installed.
func Doctor(ctx context.Context, c *catalog.Catalog) ([]string, error) {
	// Before anything is fetched, so that this fails fast.
	for _, name := range c.Names() {
		s := c.Skills[name]
		if r, ok := c.Lock[s.Repository]; !ok || r.Ref != s.Ref {
			return nil, fmt.Errorf("%s is not locked; run skilt sync first", s.Repository)
		}
	}
	client := source.NewClient()
	defer client.Close()

	// For each repository: the name of each upstream skill by its directory, and
	// the names that are broken there.
	upstream := map[string]map[string]string{}
	references := map[string][]reference{}
	var findings []string
	for _, name := range c.Names() {
		s := c.Skills[name]
		commit := c.Lock[s.Repository].Commit
		if upstream[s.Repository] == nil {
			names, err := upstreamNames(ctx, client, s.Repository, commit)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", s.Repository, err)
			}
			upstream[s.Repository], references[s.Repository] = names, brokenReferences(c, s.Repository, names)
		}
		files, err := renderAt(ctx, client, c, name, commit)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		// A skill naming itself is not a reference to another skill.
		own := upstream[s.Repository][s.Path]
		for _, f := range files {
			// A NUL byte means a binary file.
			if bytes.IndexByte(f.Data, 0) >= 0 {
				continue
			}
			number := 0
			for line := range bytes.Lines(f.Data) {
				number++
				for _, r := range references[s.Repository] {
					if r.name != own && r.pattern.Match(line) {
						findings = append(findings, fmt.Sprintf("%s: %s:%d: %q %s", name, f.Path, number, r.name, r.problem))
					}
				}
			}
		}
	}
	return findings, nil
}

// upstreamNames returns the name of every skill in repository at commit, by its
// directory. It skips directories whose SKILL.md has no name.
func upstreamNames(ctx context.Context, client *source.Client, repository, commit string) (map[string]string, error) {
	manifests, err := client.Manifests(ctx, repository, commit)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for dir, manifest := range manifests {
		if name, err := render.Name(manifest); err == nil && name != "" {
			names[dir] = name
		}
	}
	return names, nil
}

// brokenReferences returns, in order of name, the upstream names of repository
// that do not lead to their skill in this catalog.
func brokenReferences(c *catalog.Catalog, repository string, upstream map[string]string) []reference {
	var broken []reference
	for _, name := range slices.Compact(slices.Sorted(maps.Values(upstream))) {
		other, taken := c.Skills[name]
		if taken && other.Repository == repository && upstream[other.Path] == name {
			continue
		}
		problem := "is not in the catalog"
		for _, installed := range c.Names() {
			if s := c.Skills[installed]; s.Repository == repository && upstream[s.Path] == name {
				problem = fmt.Sprintf("is installed as %q", installed)
				break
			}
		}
		if taken && other.Repository != repository {
			problem += "; that name is a skill from " + other.Repository
		}
		// A whole name: not part of a longer word or name.
		const boundary = `[^\pL\pN_-]`
		pattern := regexp.MustCompile(`(?:^|` + boundary + `)` + regexp.QuoteMeta(name) + `(?:$|` + boundary + `)`)
		broken = append(broken, reference{name, problem, pattern})
	}
	return broken
}
