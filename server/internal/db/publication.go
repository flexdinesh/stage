package db

import (
	"context"
	"errors"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

// Published results (#901, ADR 0033 "Results", docs/storage.md "Published
// results"). On a Teams v1 server a done report, or an observation carrying
// a declared harness's structured result, publishes the work's shareable
// result: summary, selected links, PR and commit. The publisher takes only
// that explicit metadata, sanitizes it and never reads the reporter,
// worktree, branch, final reply, conversation or approvals, so a
// publication is safe for everyone who sees the task. Publication is
// separate from acceptance: an acceptance pins the publication it saw, and
// only an accepted result releases dependents.

type Publication = store.Publication

// publicationVersion is the sanitizing rule set new publications follow.
const publicationVersion = 1

// Shareable is the explicit metadata a publication is made from.
type Shareable struct {
	Summary string
	Links   []ReportLink
	PRURL   string
	Commit  string
}

// PublishedResult is the one result projection every audience of a task
// reads (#901; #902, #903 and #908 consume it): what the work produced,
// never live session content. Absent fields are omitted, never invented.
// Source is report or observation for a publication, snapshot for an
// accepted result captured before publications (its verified report
// fields only).
type PublishedResult struct {
	Summary     *string      `json:"summary,omitempty"`
	Links       []ReportLink `json:"links,omitempty"`
	PRURL       *string      `json:"prUrl,omitempty"`
	Commit      *string      `json:"commit,omitempty"`
	Source      string       `json:"source"`
	PublishedAt time.Time    `json:"publishedAt"`
}

// ResultSnapshot is PublishedResult's source for an accepted result that
// pinned no publication.
const ResultSnapshot = "snapshot"

// PublicationResult projects publication p.
func PublicationResult(p Publication) *PublishedResult {
	r := &PublishedResult{Summary: p.Summary, PRURL: p.PRURL, Commit: p.Commit, Source: p.Source, PublishedAt: p.CreatedAt}
	if len(p.Links) > 0 {
		r.Links = slices.Clone(p.Links)
	}
	return r
}

// SharedResult is accepted result a for any audience of its task: the
// publication it pinned, else (a snapshot captured before publications)
// only what a verified report named: the summary when the snapshot records
// a report (ReportedBy, set by acceptReport), never an observed reply, and
// links, PR and commit that pass today's rules. Nil when nothing is
// shareable. The stored snapshot is never changed.
func SharedResult(a Acceptance) *PublishedResult {
	if a.Published != nil {
		return PublicationResult(*a.Published)
	}
	e := a.Evidence
	in := Shareable{Links: e.Links}
	if e.ReportedBy != nil && e.Reply != nil {
		in.Summary = *e.Reply
	}
	if e.PRURL != nil {
		in.PRURL = *e.PRURL
	}
	if e.Commit != nil {
		in.Commit = *e.Commit
	}
	private := []string{}
	if e.SessionLink != nil {
		private = append(private, *e.SessionLink)
	}
	if e.Reporter != nil && e.Reporter.URL != "" {
		private = append(private, e.Reporter.URL)
	}
	p, ok := sanitizeShareable(in, private)
	if !ok {
		return nil
	}
	return &PublishedResult{Summary: p.Summary, Links: p.Links, PRURL: p.PRURL, Commit: p.Commit, Source: ResultSnapshot, PublishedAt: a.CapturedAt}
}

// publishTx publishes in for task t's attempt from source, in the caller's
// write (which holds the task lock). It never fails on content: unsafe
// fields are omitted, and nothing is written when nothing shareable
// remains, when it equals the task's newest publication of the same
// attempt (a retry), or when an observation would follow a report of the
// same attempt. private lists further session URLs to leave out (a
// reporter's URL). Returns the publication the task's result now is for
// this attempt (nil: none written or matched).
func publishTx(ctx context.Context, tx store.Tx, t Task, source string, in Shareable, private []string) (*Publication, error) {
	sessions, err := tx.Tasks().Sessions(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	for _, s := range sessions {
		l := s.Observation.Links
		private = append(private, l.Web, l.Native)
	}
	if t.SessionIdentityID != nil {
		o, err := tx.Observations().Get(ctx, *t.SessionIdentityID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return nil, err
		}
		if err == nil {
			private = append(private, o.Links.Web, o.Links.Native)
		}
	}
	clean, ok := sanitizeShareable(in, private)
	if !ok {
		return nil, nil
	}
	var attempt *int
	if t.LaunchAttempt > 0 {
		n := t.LaunchAttempt
		attempt = &n
	}
	latest, err := tx.Publications().Latest(ctx, t.ID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if err == nil && sameAttempt(latest.Attempt, attempt) {
		if source == store.PublicationObservation && latest.Source == store.PublicationReport {
			// The report decided this attempt's result.
			return nil, nil
		}
		if latest.Source == source && sameShareable(latest, clean) {
			return &latest, nil
		}
	}
	p, err := tx.Publications().Insert(ctx, store.NewPublication{TaskID: t.ID, Attempt: attempt, Version: publicationVersion, Source: source,
		Summary: clean.Summary, Links: clean.Links, PRURL: clean.PRURL, Commit: clean.Commit})
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// pinCandidate is the publication an acceptance of task t pins now: its
// newest, when it belongs to t's current attempt (nil otherwise, and
// always on servers that never publish).
func pinCandidate(ctx context.Context, tx store.Tx, t Task) (*Publication, error) {
	p, err := tx.Publications().Latest(ctx, t.ID)
	if errors.Is(err, ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var attempt *int
	if t.LaunchAttempt > 0 {
		n := t.LaunchAttempt
		attempt = &n
	}
	if !sameAttempt(p.Attempt, attempt) {
		return nil, nil
	}
	return &p, nil
}

// LatestResults are the newest published results of ids that have one
// (one read; callers have already authorized the tasks).
func (s *Store) LatestResults(ctx context.Context, ids []int64) (map[int64]*PublishedResult, error) {
	return read(ctx, s, func(tx store.Tx) (map[int64]*PublishedResult, error) {
		list, err := tx.Publications().LatestFor(ctx, ids)
		if err != nil {
			return nil, err
		}
		out := make(map[int64]*PublishedResult, len(list))
		for id, p := range list {
			out[id] = PublicationResult(p)
		}
		return out, nil
	})
}

func sameAttempt(a, b *int) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func sameShareable(p Publication, c store.NewPublication) bool {
	return equalPtr(p.Summary, c.Summary) && equalPtr(p.PRURL, c.PRURL) && equalPtr(p.Commit, c.Commit) && slices.Equal(p.Links, c.Links)
}

// Sanitizing rules (publicationVersion 1).
const (
	publishSummaryMax = reportMaxBytes
	publishLinksMax   = linksMax
	publishLabelMax   = linkLabelMax
)

var commitPattern = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)

// credentialKeys are query or fragment parameters that carry a secret; a
// URL naming one is left out.
var credentialKeys = []string{"token", "access_token", "id_token", "refresh_token", "auth", "authorization", "key", "api_key", "apikey",
	"secret", "client_secret", "password", "passwd", "pwd", "sig", "signature", "x-amz-signature", "x-amz-credential", "x-amz-security-token", "session", "sessionid", "code"}

// sanitizeShareable keeps in's shareable fields (ok false: none remain).
// private are session URLs: a link at or under one is left out.
func sanitizeShareable(in Shareable, private []string) (store.NewPublication, bool) {
	var out store.NewPublication
	if s := strings.TrimSpace(in.Summary); s != "" && utf8.ValidString(s) {
		if len(s) > publishSummaryMax {
			s = truncateUTF8(s, publishSummaryMax)
		}
		out.Summary = &s
	}
	if c := strings.TrimSpace(in.Commit); commitPattern.MatchString(c) {
		c = strings.ToLower(c)
		out.Commit = &c
	}
	if u, ok := shareableURL(in.PRURL, private); ok {
		out.PRURL = &u
	}
	for _, l := range in.Links {
		if len(out.Links) == publishLinksMax {
			break
		}
		label := strings.TrimSpace(l.Label)
		if label == "" || !utf8.ValidString(label) || len(label) > publishLabelMax || looksLocal(label) {
			continue
		}
		u, ok := shareableURL(l.URL, private)
		if !ok {
			continue
		}
		link := ReportLink{Label: label, URL: u}
		if !slices.Contains(out.Links, link) {
			out.Links = append(out.Links, link)
		}
	}
	ok := out.Summary != nil || out.Commit != nil || out.PRURL != nil || len(out.Links) > 0
	return out, ok
}

// shareableURL is raw when it is an absolute http(s) URL on a public host
// with no credentials and not a session's URL.
func shareableURL(raw string, private []string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > refMaxBytes || !utf8.ValidString(raw) || strings.ContainsAny(raw, " \t\r\n\\") {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil {
		return "", false
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "https" && scheme != "http" {
		return "", false
	}
	if !publicHost(u.Hostname()) {
		return "", false
	}
	if credentialParams(u.RawQuery) || credentialParams(u.Fragment) {
		return "", false
	}
	for _, p := range private {
		if underURL(raw, p) {
			return "", false
		}
	}
	return raw, true
}

// publicHost: a DNS name with a dot (not localhost, .local, .localhost,
// .internal, .lan or .home.arpa) or a global unicast IP outside private
// ranges.
func publicHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsGlobalUnicast() && !ip.IsPrivate()
	}
	if !strings.Contains(host, ".") {
		return false
	}
	for _, suffix := range []string{".localhost", ".local", ".internal", ".lan", ".home.arpa", ".localdomain"} {
		if strings.HasSuffix(host, suffix) {
			return false
		}
	}
	return true
}

func credentialParams(raw string) bool {
	if raw == "" {
		return false
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return true
	}
	for k := range values {
		if slices.Contains(credentialKeys, strings.ToLower(k)) {
			return true
		}
	}
	return false
}

// underURL: raw is session URL p or under it (same scheme, host and a path
// at or below p's).
func underURL(raw, p string) bool {
	p = strings.TrimSpace(p)
	if p == "" {
		return false
	}
	if strings.EqualFold(raw, p) {
		return true
	}
	a, err1 := url.Parse(raw)
	b, err2 := url.Parse(p)
	if err1 != nil || err2 != nil || b.Host == "" {
		return strings.HasPrefix(strings.ToLower(raw), strings.ToLower(p))
	}
	if !strings.EqualFold(a.Host, b.Host) {
		return false
	}
	base := strings.TrimSuffix(b.Path, "/")
	return a.Path == base || strings.HasPrefix(a.Path, base+"/") || base == ""
}

// looksLocal: a label that itself names a URL, a local path or a home
// directory.
func looksLocal(s string) bool {
	if strings.Contains(s, "://") {
		return true
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~") || strings.HasPrefix(s, `\\`) {
		return true
	}
	return len(s) >= 3 && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
}

func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// PublishObservedResult publishes r, a declared harness's structured
// result for task id's current execution (#901), in the caller's
// observation write. The coordinator calls it on Teams v1 servers only,
// after its stale, closed, completed, agent-run and self-report guards.
func (s *Store) PublishObservedResult(ctx context.Context, id int64, r execution.Result) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if err := tx.Tasks().Lock(ctx, id); err != nil {
			return err
		}
		t, err := tx.Tasks().Get(ctx, id)
		if err != nil {
			return err
		}
		share := Shareable{Summary: r.Summary, PRURL: r.PRURL, Commit: r.Commit}
		for _, l := range r.Links {
			share.Links = append(share.Links, ReportLink{Label: l.Label, URL: l.URL})
		}
		_, err = publishTx(ctx, tx, t, store.PublicationObservation, share, nil)
		return err
	})
}
