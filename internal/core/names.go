package core

import (
	"path"
	"regexp"
	"strings"

	"github.com/VGRichi/Reforge/internal/system"
	"github.com/VGRichi/Reforge/internal/version"
)

// Matching names: apps' names in Installed apps, repositories' names, and file and folder names.

var (
	notAlphanumeric  = regexp.MustCompile(`[^a-zA-Z0-9]`)
	versionInName    = regexp.MustCompile(`(?i)(^|[^\w.])v?\d+(?:\.\d+)+[\w.+-]*`)
	endsInDigit      = regexp.MustCompile(`\d$`)
	startsWithNumber = regexp.MustCompile(`^\.?\d`)
	archInName       = regexp.MustCompile(`(?i)x86_64|(win|windows|linux|macos|osx|x|amd|arm|aarch|ia)(32|64)|win(dows)?(7|8\.1|8|10|11)|x86|i[3-6]86|armv[5-8]|(32|64)-?bit`)
	dottedVersion    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9.])v?(\d+(?:\.\d+)+)`)
	spaces           = regexp.MustCompile(`\s{2,}`)
	repoLink         = regexp.MustCompile(`(?i)github\.com/([\w.-]+)/([\w.-]+)`)
	notOwners        = map[string]bool{"sponsors": true, "orgs": true, "apps": true, "features": true, "settings": true}
)

// simple is a name in lower case without punctuation, for comparing: "Optiscaler_0.9" is "optiscaler09".
func simple(s string) string { return strings.ToLower(notAlphanumeric.ReplaceAllString(s, "")) }

// firstWord is the simple form of a name's first word: "notepad" for "Notepad++ (64-bit x64)".
func firstWord(name string) string {
	if fields := strings.Fields(name); len(fields) > 0 {
		return simple(fields[0])
	}
	return ""
}

// BaseName leaves the version out of an installed name ("PhotoCraft 1.2.3 (x64)" is "PhotoCraft (x64)"),
// since it changes with every update.
func BaseName(name string) string {
	return strings.TrimSpace(spaces.ReplaceAllString(versionInName.ReplaceAllString(name, "$1"), " "))
}

// FindProgram finds the installed app for a tracked name, closest first: the same name, then the same
// name once version numbers are left out, then the shortest name with the name in it (so "Git" is Git,
// not "GitHub Desktop").
func FindProgram(programs []system.Program, name string) *system.Program {
	lower, base := strings.ToLower(name), BaseName(name)
	var sameBase, part *system.Program
	for i := range programs {
		p := &programs[i]
		switch {
		case strings.EqualFold(p.Name, name):
			return p
		case base != "" && strings.EqualFold(BaseName(p.Name), base):
			if sameBase == nil {
				sameBase = p
			}
		case strings.Contains(strings.ToLower(p.Name), lower):
			if part == nil || len(p.Name) < len(part.Name) {
				part = p
			}
		}
	}
	if sameBase != nil {
		return sameBase
	}
	return part
}

// repoFromLinks is the GitHub repository an installed app's links point to, or "".
func repoFromLinks(links []string) string {
	m := repoLink.FindStringSubmatch(strings.Join(links, " "))
	if m == nil || notOwners[strings.ToLower(m[1])] {
		return ""
	}
	return m[1] + "/" + strings.TrimSuffix(m[2], ".git")
}

// namedLike reports whether a file or folder name contains the repository's name ("Optiscaler_0.9.4"
// for optiscaler/OptiScaler).
func namedLike(name, repo string) bool {
	leaf := simple(path.Base(repo))
	return leaf != "" && strings.Contains(simple(name), leaf)
}

// withoutRepoName leaves the repository's name out of a file, folder or tag name, since digits in it aren't
// the version: "d3d8to9-1.2.3" is "-1.2.3". Digits that may belong to the version stay: for o/foo2,
// "foo-2.1" is still 2.1.
func withoutRepoName(name, repo string) string {
	leaf := simple(path.Base(repo))
	if leaf == "" {
		return name
	}
	// With any punctuation between its letters, like the _ in Opti_Scaler
	at := regexp.MustCompile(`(?i)` + strings.Join(strings.Split(leaf, ""), `[^a-z0-9]*`)).FindStringIndex(name)
	if at == nil || (endsInDigit.MatchString(leaf) && startsWithNumber.MatchString(name[at[1]:])) {
		return name
	}
	return name[:at[0]] + " " + name[at[1]:]
}

// versionPart is the part of a file, folder or tag name that its version is in. It leaves out digits in the
// repository's name (d3d8to9) and in the system's (win64, win10), and prefers a number with dots that
// stands on its own: "tool-net8.0-1.2" is 1.2.
func versionPart(name, repo string) string {
	name = archInName.ReplaceAllString(withoutRepoName(name, repo), " ")
	if m := dottedVersion.FindStringSubmatch(name); m != nil {
		return m[1]
	}
	return name
}

// versionOf is the version in a repository's file, folder or tag name, or nil.
func versionOf(name, repo string) version.Version { return version.Parse(versionPart(name, repo)) }

// sameRelease reports whether two names or tags of a repository have the same version, however each is
// written.
func sameRelease(a, b, repo string) bool {
	return a == b || version.Same(versionPart(a, repo), versionPart(b, repo))
}

// sameName reports whether a typed name and a repository's name are the same, with + spelled out
// ("optiscaler" and "OptiScaler", "notepad++" and "notepad-plus-plus").
func sameName(name, leaf string) bool {
	return simple(name) != "" && simple(searchWords(name)) == simple(leaf)
}

// searchWords is a name as words GitHub's search understands: it ignores symbols, so "notepad++" would
// find nothing, while "notepad plus plus" finds notepad-plus-plus.
func searchWords(name string) string {
	return strings.Join(strings.Fields(notAlphanumeric.ReplaceAllString(strings.ReplaceAll(name, "+", " plus "), " ")), " ")
}
