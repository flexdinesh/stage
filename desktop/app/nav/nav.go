// Package nav is the desktop app's URL policy (docs/desktop.md): which
// navigations the main window allows, what opens in the browser or another
// app, which windows may open, and how <identity>:// deep links map to app
// paths. It is pure Go, without MyGo, and table-tested.
package nav

import (
	"errors"
	"net/url"
	"regexp"
	"strings"

	"github.com/flexdinesh/stage/desktop/app/target"
)

// AppOrigin is the origin of the app's own pages (bridge B).
const AppOrigin = "mygo://localhost"

// Action is what to do with a URL.
type Action int

// Actions.
const (
	// Deny: refuse it (and log).
	Deny Action = iota
	// Allow: let the page load it.
	Allow
	// External: open it in the default browser (http, https).
	External
	// OpenApp: hand it to the OS (t3code://), falling back to T3's web
	// page.
	OpenApp
	// InApp: show Path in the main window (a deep link or an app link
	// opened as a new window).
	InApp
	// Child: open it in a child window without bindings
	// (PageOptions.Untrusted): an attachment opened with target=_blank.
	Child
)

func (a Action) String() string {
	return [...]string{"deny", "allow", "external", "open-app", "in-app", "child"}[a]
}

// Decision is the policy's answer for one URL.
type Decision struct {
	Action Action
	// URL is the URL to load, open or hand over.
	URL string
	// Path is the app path for InApp.
	Path string
	// Reason explains a denial.
	Reason string
}

// Policy decides navigations for one app identity.
type Policy struct {
	// Identity is the deep-link scheme (`stage`, `stage-dev`).
	Identity string
	// DevOrigin is the dev server's origin (MYGO_DEV_URL) in a development
	// build, "" otherwise: pages load from there instead of AppOrigin.
	DevOrigin string
}

// DevOriginOf returns the origin (scheme://host[:port]) of a dev server
// URL, "" when it is not an http(s) URL.
func DevOriginOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme + "://" + u.Host)
}

func origin(u *url.URL) string { return strings.ToLower(u.Scheme + "://" + u.Host) }

// own reports whether u is one of the app's pages.
func (p Policy) own(u *url.URL) bool {
	o := origin(u)
	return o == AppOrigin || (p.DevOrigin != "" && o == p.DevOrigin)
}

var attachmentPath = regexp.MustCompile(`^/api/attachments/[0-9]+$`)

// Navigate decides a main-frame navigation (Page.OnWillNavigate): the
// app's own pages load; web links open in the browser, T3 links in T3,
// deep links in the app; anything else is denied.
func (p Policy) Navigate(raw string) Decision {
	u, err := url.Parse(raw)
	if err != nil {
		return Decision{Action: Deny, URL: raw, Reason: "unparseable URL"}
	}
	if p.own(u) {
		return Decision{Action: Allow, URL: raw}
	}
	return p.foreign(u, raw)
}

// Open decides a window.open() or target=_blank request
// (Page.SetWindowOpenHandler): attachments open in an untrusted child
// window, other app pages in the main window, the rest as Navigate.
func (p Policy) Open(raw string) Decision {
	u, err := url.Parse(raw)
	if err != nil {
		return Decision{Action: Deny, URL: raw, Reason: "unparseable URL"}
	}
	if p.own(u) {
		if attachmentPath.MatchString(u.Path) && (u.RawQuery == "" || scopedAttachment(u.Query())) {
			return Decision{Action: Child, URL: raw}
		}
		return Decision{Action: InApp, Path: appPath(u), URL: raw}
	}
	return p.foreign(u, raw)
}

// scopedAttachment reports an attachment query of exactly one non-empty
// target scope and at most one team (`teamId`, Teams v1), nothing else.
func scopedAttachment(q url.Values) bool {
	if len(q[target.AttachmentTarget]) != 1 || q.Get(target.AttachmentTarget) == "" {
		return false
	}
	switch len(q) {
	case 1:
		return true
	case 2:
		return len(q["teamId"]) == 1 && taskNum.MatchString(q.Get("teamId"))
	}
	return false
}

// ChildNavigate decides a navigation in an attachment window: it stays on
// its attachment; web links open in the browser; nothing else loads.
func (p Policy) ChildNavigate(current, raw string) Decision {
	if raw == current {
		return Decision{Action: Allow, URL: raw}
	}
	u, err := url.Parse(raw)
	if err == nil && (u.Scheme == "http" || u.Scheme == "https") && !p.own(u) {
		return Decision{Action: External, URL: raw}
	}
	return Decision{Action: Deny, URL: raw, Reason: "attachment windows do not navigate"}
}

// External decides a page's request to open a web page (Links.openExternal).
func (p Policy) External(raw string) Decision {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return Decision{Action: Deny, URL: raw, Reason: "only http(s) pages open in the browser"}
	}
	return Decision{Action: External, URL: raw}
}

// App decides a page's request to open an app link (Links.openApp): T3
// thread links go to the OS, deep links of this app to the app.
func (p Policy) App(raw string) Decision {
	u, err := url.Parse(raw)
	if err != nil {
		return Decision{Action: Deny, URL: raw, Reason: "unparseable URL"}
	}
	switch d := p.foreign(u, raw); d.Action {
	case OpenApp, InApp:
		return d
	}
	return Decision{Action: Deny, URL: raw, Reason: "not a T3 or Stage app link"}
}

func (p Policy) foreign(u *url.URL, raw string) Decision {
	switch scheme := strings.ToLower(u.Scheme); {
	case scheme == "http" || scheme == "https":
		if u.Host == "" || u.User != nil {
			return Decision{Action: Deny, URL: raw, Reason: "web link without host or with credentials"}
		}
		return Decision{Action: External, URL: raw}
	case scheme == "t3code":
		if _, _, ok := t3Thread(u); !ok {
			return Decision{Action: Deny, URL: raw, Reason: "not a t3code://threads/<env>/<id> link"}
		}
		return Decision{Action: OpenApp, URL: raw}
	case p.deepScheme(u):
		path, ok := p.DeepLink(raw)
		if !ok {
			return Decision{Action: Deny, URL: raw, Reason: "unknown deep link"}
		}
		return Decision{Action: InApp, Path: path, URL: raw}
	}
	return Decision{Action: Deny, URL: raw, Reason: "scheme " + u.Scheme + " is not allowed"}
}

// appPath is u's path with its query and fragment.
func appPath(u *url.URL) string {
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	if u.Fragment != "" {
		p += "#" + u.EscapedFragment()
	}
	return p
}

var taskNum = regexp.MustCompile(`^[1-9][0-9]{0,17}$`)

var (
	// stageScheme matches every Stage app's deep-link scheme.
	stageScheme = regexp.MustCompile(`^stage(-[a-z0-9-]+)?$`)
	// installation is a Stage server's durable id.
	installation = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
	// openCode is the one-time code of a link a browser handed over.
	openCode = regexp.MustCompile(`^[A-Z2-7]{16,64}$`)
)

// deepScheme reports whether u is a deep link this app opens: its own
// scheme, or another Stage app's when the link names its server.
func (p Policy) deepScheme(u *url.URL) bool {
	if p.Identity == "" {
		return false
	}
	if strings.EqualFold(u.Scheme, p.Identity) {
		return true
	}
	return stageScheme.MatchString(strings.ToLower(u.Scheme)) && installation.MatchString(u.Query().Get("server"))
}

// LinkServer is the server a deep link names: its installation id and its
// address (`?server=<id>&url=<base>`), "" for what the link leaves out. The
// address is only offered to the person, never dialed on its own.
func LinkServer(raw string) (id, base string) {
	u, err := url.Parse(raw)
	if err != nil || !stageScheme.MatchString(strings.ToLower(u.Scheme)) {
		return "", ""
	}
	q := u.Query()
	if id = q.Get("server"); !installation.MatchString(id) {
		return "", ""
	}
	if base, err = target.NormalizeURL(q.Get("url")); err != nil {
		base = ""
	}
	return id, base
}

// WebRecord splits a web link to a Stage record's page
// (https://host/tasks/12) into its server's address and app path; ok false
// for any other page.
func WebRecord(raw string) (base, path string, ok bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", "", false
	}
	if base, err = target.NormalizeURL(u.Scheme + "://" + u.Host); err != nil {
		return "", "", false
	}
	segs, ok := segments(u)
	if !ok {
		return "", "", false
	}
	if path, ok = recordPath(segs, u); !ok || strings.HasSuffix(path, "/") {
		return "", "", false
	}
	return base, path, true
}

// segments splits the escaped path, so an encoded slash stays in its
// segment.
func segments(u *url.URL) ([]string, bool) {
	var segs []string
	for _, s := range strings.Split(strings.Trim(u.EscapedPath(), "/"), "/") {
		if s == "" {
			continue
		}
		seg, err := url.PathUnescape(s)
		if err != nil {
			return nil, false
		}
		segs = append(segs, seg)
	}
	return segs, true
}

// recordPath is the app path of segs. A team's link (`t/4/tasks/12`, Teams
// v1) keeps its team; the page checks the membership before opening it.
func recordPath(segs []string, u *url.URL) (string, bool) {
	team := ""
	if len(segs) >= 2 && segs[0] == "t" && taskNum.MatchString(segs[1]) {
		team, segs = "/t/"+segs[1], segs[2:]
	}
	path, ok := deepPath(segs, u)
	if !ok {
		return "", false
	}
	return team + path, true
}

// DeepLink maps an <identity>:// link to an app path: tasks/<n>, trees/<n>,
// schedules/<n>, notes/<n> and projects/<n> → the same path, goals/<n>
// (a note's old name) → /notes/<n>,
// connections/<c>/sessions/<id> → that path (id escaped), and the bare
// scheme → /. A task or tree link keeps a valid `entry=<n>` (a journal
// entry), and any link the one-time `open=<code>` of the browser that handed
// it over; any other query (LinkServer reads the server) and the fragment
// are ignored. The kind may be the
// host (`stage://tasks/12`) or follow a `localhost` host
// (`stage://localhost/tasks/12`). A Teams v1 link keeps its `t/<team>`
// prefix (`stage://t/4/tasks/12` → /t/4/tasks/12): the page opens it after
// checking the membership; no host is dialed.
func (p Policy) DeepLink(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil || !p.deepScheme(u) || u.User != nil || u.Port() != "" {
		return "", false
	}
	segs, ok := segments(u)
	if !ok {
		return "", false
	}
	if host := strings.ToLower(u.Hostname()); host != "" && host != "localhost" {
		segs = append([]string{host}, segs...)
	}
	path, ok := recordPath(segs, u)
	if !ok {
		return "", false
	}
	if code := u.Query().Get("open"); openCode.MatchString(code) {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		path += sep + "open=" + code
	}
	return path, true
}

func deepPath(segs []string, u *url.URL) (string, bool) {
	switch {
	case len(segs) == 0:
		return "/", true
	case len(segs) == 2 && (segs[0] == "tasks" || segs[0] == "trees") && taskNum.MatchString(segs[1]):
		path := "/" + segs[0] + "/" + segs[1]
		if entry := u.Query().Get("entry"); taskNum.MatchString(entry) {
			path += "?entry=" + entry
		}
		return path, true
	case len(segs) == 2 && (segs[0] == "schedules" || segs[0] == "notes" || segs[0] == "projects") && taskNum.MatchString(segs[1]):
		return "/" + segs[0] + "/" + segs[1], true
	case len(segs) == 2 && segs[0] == "goals" && taskNum.MatchString(segs[1]):
		return "/notes/" + segs[1], true
	case len(segs) == 4 && segs[0] == "connections" && taskNum.MatchString(segs[1]) && segs[2] == "sessions" &&
		segs[3] != "" && segs[3] != "." && segs[3] != "..":
		return "/connections/" + segs[1] + "/sessions/" + url.PathEscape(segs[3]), true
	}
	return "", false
}

// t3Thread parses t3code://threads/<env>/<id>.
func t3Thread(u *url.URL) (env, id string, ok bool) {
	if !strings.EqualFold(u.Scheme, "t3code") || !strings.EqualFold(u.Host, "threads") {
		return "", "", false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// T3WebURL is the T3 web page of a t3code://threads/<env>/<id> link:
// <publicURL>/<env>/<id>, as the server builds t3WebUrl.
func T3WebURL(publicURL, raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	env, id, ok := t3Thread(u)
	if !ok {
		return "", errors.New("not a t3code://threads/<env>/<id> link")
	}
	base, err := url.Parse(strings.TrimRight(publicURL, "/"))
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.Host == "" {
		return "", errors.New("T3 public URL is not an http(s) URL")
	}
	return base.String() + "/" + url.PathEscape(env) + "/" + url.PathEscape(id), nil
}

var reviewPath = regexp.MustCompile(`^/tasks/[1-9][0-9]{0,17}/session#review-[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)

// AlertPath validates the app path a native notification click opens:
// /tasks/<n>, /trees/<n>, /schedules/<n>, /machines/<n>/settings, /settings and /?inbox, exactly
// (only the exact private review fragment is allowed; historical /sessions and #answer paths are
// rejected). It returns p unchanged when allowed.
func AlertPath(p string) (string, bool) {
	if reviewPath.MatchString(p) {
		return p, true
	}
	switch p {
	case "/settings", "/?inbox":
		return p, true
	}
	for _, prefix := range []string{"/tasks/", "/trees/", "/schedules/"} {
		if n, ok := strings.CutPrefix(p, prefix); ok && taskNum.MatchString(n) {
			return p, true
		}
	}
	if n, ok := strings.CutPrefix(p, "/machines/"); ok {
		if n, ok = strings.CutSuffix(n, "/settings"); ok && taskNum.MatchString(n) {
			return p, true
		}
	}
	return "", false
}
