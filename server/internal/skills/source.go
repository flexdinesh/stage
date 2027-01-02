package skills

import (
	"fmt"
	"io/fs"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/flexdinesh/stage/server/internal/db"
)

// source is where a person says skills are: a repository, and optionally a
// branch, tag or commit and a folder.
type source struct {
	repo        string // owner/name
	ref, folder string
	// tree is what follows /tree/ in a link: a ref, which can have slashes,
	// and a folder.
	tree string
}

var (
	validOwner = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}$`)
	validRepo  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	commitSHA  = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// parseSource reads owner/name or a github.com link. ref and folder add to it.
func parseSource(text, ref, folder string) (source, error) {
	text = strings.TrimSpace(text)
	s := source{ref: strings.TrimSpace(ref), folder: strings.Trim(strings.TrimSpace(folder), "/")}
	path := text
	if strings.Contains(text, "://") || strings.HasPrefix(text, "github.com/") || strings.HasPrefix(text, "www.github.com/") {
		if !strings.Contains(text, "://") {
			text = "https://" + text
		}
		u, err := url.Parse(text)
		if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host != "github.com" && u.Host != "www.github.com" {
			return s, db.Invalid("Skills come from public GitHub repositories only. Enter owner/name or a github.com link.")
		}
		path = u.Path
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) > 3 && (parts[2] == "tree" || parts[2] == "blob") {
		s.tree = strings.Join(parts[3:], "/")
		if parts[2] == "blob" { // a link to SKILL.md itself
			s.tree = strings.TrimSuffix(s.tree, "/SKILL.md")
		}
		parts = parts[:2]
	}
	if len(parts) != 2 {
		return s, db.Invalid("Enter owner/name or a github.com link to a repository, branch, tag or folder.")
	}
	s.repo = parts[0] + "/" + strings.TrimSuffix(parts[1], ".git")
	if err := checkRepo(s.repo); err != nil {
		return s, err
	}
	if s.tree != "" && (s.ref != "" || s.folder != "") {
		return s, db.Invalid("The link names a branch or folder already. Leave ref and folder out.")
	}
	for _, r := range []string{s.ref, s.tree} {
		if r != "" {
			if err := checkRef(r); err != nil {
				return s, err
			}
		}
	}
	return s, checkFolder(s.folder)
}

func checkRepo(repo string) error {
	owner, name, _ := strings.Cut(repo, "/")
	if !validOwner.MatchString(owner) || !validRepo.MatchString(name) || name == "." || name == ".." {
		return db.Invalid("%q is not a GitHub repository. Enter owner/name.", repo)
	}
	return nil
}

func checkRef(ref string) error {
	if !fs.ValidPath(ref) || ref == "." || len(ref) > 1024 || strings.Contains(ref, "..") || strings.ContainsAny(ref, `~^:?*[\`) || strings.ContainsFunc(ref, unicode.IsControl) {
		return db.Invalid("%q is not a branch, tag or commit.", ref)
	}
	return nil
}

func checkFolder(folder string) error {
	if folder != "" && (!fs.ValidPath(folder) || folder == "." || len(folder) > 1024 || strings.ContainsFunc(folder, unicode.IsControl)) {
		return db.Invalid("%q is not a folder in the repository.", folder)
	}
	return nil
}

// escape is a path for a URL, its slashes kept.
func escape(path string) string {
	parts := strings.Split(path, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

// at names a commit in messages.
func at(repo, commit string) string { return fmt.Sprintf("%s at %.7s", repo, commit) }
