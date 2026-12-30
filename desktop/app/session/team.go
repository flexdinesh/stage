package session

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/desktop/app/target"
)

// teamRecord is the team a sign-in last selected (Teams v1), stored apart
// from the credential and bound to the sign-in's opaque scope and verified
// account. It never holds a credential.
type teamRecord struct {
	Scope   string `json:"scope"`
	Account int64  `json:"account"`
	Team    int64  `json:"team"`
}

// view is the page's current team view of one sign-in.
type view struct {
	gen    uint64
	team   int64
	ctx    context.Context
	cancel context.CancelFunc
}

// View is the page's team view of a target's sign-in (Teams v1). The zero
// value (Teams false) is a personal, pre-Teams or not yet selected view.
type View struct {
	// Generation is the view generation the page sends with scoped requests.
	Generation uint64
	// Teams: the page selected through Teams v1 on this sign-in.
	Teams bool
	// Team is the verified team; 0 while the page shows the team chooser.
	Team int64
	// Ctx ends when this view is replaced or the sign-in ends.
	Ctx context.Context
}

var (
	// ErrStale: the page's selection names a server, account or view that is
	// no longer current.
	ErrStale = errors.New("Stage changed the server or account. Try again.")
	// ErrTeamForbidden: the signed-in account is not a member of the team.
	ErrTeamForbidden = errors.New("You are not a member of this team.")
	errSignedOut     = errors.New("Sign in to continue.")
	errUnauthorized  = errors.New("Stage session ended")
	errForbidden     = errors.New("Stage refused this request")
)

func (s *Store) teamPath(id string) string {
	return filepath.Join(s.dir, fmt.Sprintf("%x.team.json", sha256.Sum256([]byte(id))))
}

func (s *Store) readTeam(id, scope string) teamRecord {
	var r teamRecord
	if s.dir == "" || scope == "" || private(s.teamPath(id), 0o600, false) != nil {
		return teamRecord{}
	}
	b, err := os.ReadFile(s.teamPath(id))
	if err != nil || json.Unmarshal(b, &r) != nil || r.Scope != scope || r.Team <= 0 || r.Account <= 0 {
		return teamRecord{}
	}
	return r
}

// persistTeam writes or (for an empty record) removes the team file. The
// caller holds s.mu.
func (s *Store) persistTeam(id string, r teamRecord) error {
	if s.dir == "" {
		return nil
	}
	if r.Team == 0 {
		return removeFile(s.teamPath(id))
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	return writePrivate(s.dir, s.teamPath(id), b)
}

// OnTeamChanged sets the callback that runs, outside the store's lock,
// after a target's team view or saved team changed. Set it before use.
func (s *Store) OnTeamChanged(f func(target.Target)) { s.teamChanged = f }

// View is the page's current team view of t's sign-in.
func (s *Store) View(t target.Target) View {
	c := s.current(t)
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.Value == "" || c.Binding.Endpoint != endpoint(t) || c.view == nil || c.ctx.Err() != nil {
		return View{Ctx: context.Background()}
	}
	return View{Generation: c.view.gen, Teams: true, Team: c.view.team, Ctx: c.view.ctx}
}

func (s *Store) signedIn(t target.Target) (*slot, error) {
	c := s.current(t)
	if c.Value == "" || c.Binding.Endpoint != endpoint(t) || c.ctx.Err() != nil {
		return nil, errSignedOut
	}
	return c, nil
}

// Select verifies team (0: no team, the chooser) for t's current sign-in
// and makes it the page's view, which ends the previous view's requests.
// A team is saved for that sign-in and resumes after a restart. The new
// view generation is returned.
func (s *Store) Select(ctx context.Context, t target.Target, team int64) (uint64, error) {
	if team < 0 {
		return 0, ErrTeamForbidden
	}
	c, err := s.signedIn(t)
	if err != nil {
		return 0, err
	}
	rec := teamRecord{}
	if team > 0 {
		account, err := s.verifyTeam(ctx, t, c, team)
		if err != nil {
			return 0, s.verifyFailed(t, c, err)
		}
		rec = teamRecord{Scope: c.Scope, Account: account, Team: team}
	}
	s.mu.Lock()
	if s.slots[t.ID] != c || c.ctx.Err() != nil {
		s.mu.Unlock()
		return 0, ErrStale
	}
	if err := s.persistTeam(t.ID, rec); err != nil {
		s.mu.Unlock()
		return 0, err
	}
	c.team = rec
	gen := s.newViewLocked(c, team)
	s.mu.Unlock()
	if s.teamChanged != nil {
		s.teamChanged(t)
	}
	return gen, nil
}

func (s *Store) newViewLocked(c *slot, team int64) uint64 {
	if c.view != nil {
		c.view.cancel()
	}
	s.views++
	ctx, cancel := context.WithCancel(c.ctx)
	c.view = &view{gen: s.views, team: team, ctx: ctx, cancel: cancel}
	return s.views
}

// Hint is t's saved team for its current sign-in, after checking that the
// session still belongs to the account that selected it and that the
// account is still a member. A team that fails either check is forgotten.
func (s *Store) Hint(ctx context.Context, t target.Target) (int64, error) {
	c, err := s.signedIn(t)
	if err != nil {
		return 0, nil
	}
	s.mu.Lock()
	rec := c.team
	s.mu.Unlock()
	if rec.Team == 0 {
		return 0, nil
	}
	account, err := s.verifyTeam(ctx, t, c, rec.Team)
	if errors.Is(err, ErrTeamForbidden) || (err == nil && account != rec.Account) {
		return 0, s.dropTeam(t, c, rec.Team)
	}
	if err != nil {
		return 0, s.verifyFailed(t, c, err)
	}
	return rec.Team, nil
}

// TeamEnded forgets team for the sign-in scope that lost it (a team-ended
// stream event or a membership 403) and returns that view to the chooser.
// A newer sign-in or team is left alone; the credential stays.
func (s *Store) TeamEnded(t target.Target, scope string, team int64) error {
	c := s.current(t)
	if c.Scope != scope || c.Binding.Endpoint != endpoint(t) {
		return nil
	}
	return s.dropTeam(t, c, team)
}

func (s *Store) dropTeam(t target.Target, c *slot, team int64) error {
	s.mu.Lock()
	if s.slots[t.ID] != c || (c.team.Team != team && (c.view == nil || c.view.team != team)) {
		s.mu.Unlock()
		return nil
	}
	var err error
	if c.team.Team == team {
		err = s.persistTeam(t.ID, teamRecord{})
		c.team = teamRecord{}
	}
	if c.view != nil && c.view.team == team {
		s.newViewLocked(c, 0)
	}
	s.mu.Unlock()
	if s.teamChanged != nil {
		s.teamChanged(t)
	}
	return err
}

// verifyFailed clears a credential the server rejected and maps the error
// for the page.
func (s *Store) verifyFailed(t target.Target, c *slot, err error) error {
	switch {
	case errors.Is(err, errUnauthorized):
		if err := s.replace(context.Background(), t, c, credential{}); err != nil && !errors.Is(err, errChanged) {
			return err
		}
		return errSignedOut
	case errors.Is(err, errAccessChanged):
		return errSignedOut
	}
	return err
}

var errAccessChanged = errors.New("Stage server identity changed")

// verifyTeam checks, with c's credential, that t is still the installation
// c signed in to, which account c belongs to (authenticated bootstrap) and
// that this account is a member of team. It returns the account id.
func (s *Store) verifyTeam(ctx context.Context, t target.Target, c *slot, team int64) (int64, error) {
	tr := t.Transport()
	defer tr.CloseIdleConnections()
	key, err := resolve(ctx, t, tr)
	var inaccessible *targetAccessError
	if errors.As(err, &inaccessible) || (err == nil && key != c.Binding) {
		return 0, errAccessChanged
	}
	if err != nil {
		return 0, err
	}
	var me struct {
		ID int64 `json:"id"`
	}
	if err := authGet(ctx, t, tr, key, c, "/api/me", &me); errors.Is(err, errForbidden) {
		return 0, errAccessChanged
	} else if err != nil {
		return 0, err
	}
	if me.ID <= 0 {
		return 0, errors.New("Stage could not verify this account")
	}
	var membership struct {
		ID int64 `json:"id"`
	}
	if err := authGet(ctx, t, tr, key, c, "/api/teams/"+strconv.FormatInt(team, 10), &membership); errors.Is(err, errForbidden) {
		return 0, ErrTeamForbidden
	} else if err != nil {
		return 0, err
	}
	if membership.ID != team {
		return 0, ErrTeamForbidden
	}
	return me.ID, nil
}

// authGet reads path with c's credential at the verified canonical host.
// It never follows a redirect.
func authGet(ctx context.Context, t target.Target, tr http.RoundTripper, key binding, c *slot, path string, into any) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, t.BaseURL()+path, nil)
	if err != nil {
		return err
	}
	u, _ := url.Parse(key.Canonical)
	r.Host = u.Host
	r.AddCookie(&http.Cookie{Name: cookieName, Value: c.Value})
	res, err := tr.RoundTrip(r)
	if err != nil {
		if c.ctx.Err() != nil {
			return errUnauthorized
		}
		return err
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return errUnauthorized
	case res.StatusCode == http.StatusForbidden:
		return errForbidden
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("GET %s: %s", path, res.Status)
	}
	return json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(into)
}

// CheckTeam rechecks, before a notification click opens team on t, that
// t's current sign-in still verifies its installation and account and is
// a member of team. A refused membership forgets the saved team.
func (s *Store) CheckTeam(ctx context.Context, t target.Target, team int64) error {
	c, err := s.signedIn(t)
	if err != nil {
		return err
	}
	s.mu.Lock()
	rec := c.team
	s.mu.Unlock()
	account, err := s.verifyTeam(ctx, t, c, team)
	switch {
	case errors.Is(err, ErrTeamForbidden):
		_ = s.dropTeam(t, c, team)
		return err
	case err != nil:
		return s.verifyFailed(t, c, err)
	case rec.Team == team && rec.Account != account:
		_ = s.dropTeam(t, c, team)
		return ErrTeamForbidden
	}
	return nil
}
