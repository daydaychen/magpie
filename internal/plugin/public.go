package plugin

import (
	"slices"
	"strings"
)

func public(installed []Entry, listed map[string]bool, tagged []Tagged) []string {
	byRepo := map[string]string{}
	for _, t := range tagged {
		byRepo[strings.ToLower(t.Repo)] = t.Spec
		// one published on npm from its repository is installed by
		// that name too
		if t.Spec != "" && !IsGit(t.Spec) {
			listed[t.Spec] = true
		}
	}
	out := []string{}
	for _, e := range installed {
		if e.Off || IsPath(e.Spec) {
			continue
		}
		key := ""
		if IsGit(e.Spec) {
			// a repository by the repository it is, never by the package
			// name it gives, which another repository can give too
			key = byRepo[strings.ToLower(githubRepo(gitHubSpec(e.Spec)))]
		} else if n := Name(e.Spec); listed[n] {
			key = n
		}
		if key != "" && !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	return out
}

// gitHubSpec is spec as githubRepo reads it: owner/repo, GitHub's
// shorthand, as github:owner/repo.
func gitHubSpec(spec string) string {
	if !strings.Contains(spec, ":") {
		return "github:" + spec
	}
	return spec
}
