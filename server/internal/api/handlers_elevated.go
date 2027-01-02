package api

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/elevated"
	"github.com/flexdinesh/stage/server/internal/guard"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// Elevated commands (docs/reference/exec.md, ADR 0048). Agents ask and read;
// only a person decides, replies and stops, and only from Stage's own page.

// elevatedPerson refuses agents and their transports.
func (s *server) elevatedPerson(w http.ResponseWriter, r *http.Request) bool {
	return personOnly(w, r, "Only the user answers commands, in Stage.")
}

// personOnly refuses agents and their transports with msg. What people get is
// not stored.
func personOnly(w http.ResponseWriter, r *http.Request, msg string) bool {
	w.Header().Set("Cache-Control", "private, no-store")
	if !humanCaller(r) || len(r.Header.Values(agentctx.CallerHeader)) != 0 || len(r.Header.Values(principal.ToolTransportHeader)) != 0 ||
		len(r.Header.Values(principal.AgentCredentialHeader)) != 0 || len(r.Header.Values("Authorization")) != 0 || gatewayCheck(r.Context()) != nil {
		accessError(w, http.StatusForbidden, "principal_forbidden", msg)
		return false
	}
	return true
}

// elevatedPage is elevatedPerson from a page whose connection keeps a
// password private: HTTPS, this computer, or the desktop app. On a shared
// server it is the signed-in browser (secretOwner).
func (s *server) elevatedPage(w http.ResponseWriter, r *http.Request) bool {
	if !s.elevatedPerson(w, r) {
		return false
	}
	if s.secretOwner(r) != nil || s.Access == nil && privatePage(r) {
		return true
	}
	accessError(w, http.StatusForbidden, "elevated_insecure", "Open Stage over HTTPS, or on the computer it runs on, to answer commands.")
	return false
}

// answerable tells a page before anyone types whether elevatedPage will take
// its answer. Browsers send Sec-Fetch-Site only where a password is private.
func (s *server) answerable(r *http.Request) bool {
	return s.secretOwner(r) != nil || s.Access == nil && r.Header.Get("Sec-Fetch-Site") == "same-origin"
}

func privatePage(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		return false
	}
	u, err := url.Parse(r.Header.Get("Origin"))
	if err != nil {
		return false
	}
	// The guard took the origin as Stage's own, also behind a proxy that
	// rewrites Host.
	return u.Scheme == "https" && u.Host != "" || u.Scheme == "http" && guard.PrivatePeer(r) && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
}

// elevatedBody decodes a request that may hold a password: no diagnostics.
func elevatedBody(w http.ResponseWriter, r *http.Request, out any) error {
	if !secretBody(w, r, out) {
		return db.Invalid("invalid command request")
	}
	return nil
}

func (s *server) askElevated(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "private, no-store")
	c, named, err := callerSession(r.Context())
	if err != nil {
		return err
	}
	if !named || c.TaskID == 0 {
		return &db.ConflictError{Code: "session_unavailable", Msg: "Only the session of a Stage task can ask for a command."}
	}
	var in elevated.Request
	if err := elevatedBody(w, r, &in); err != nil {
		return err
	}
	st, err := s.Elevated.Ask(r.Context(), c, in)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, st)
	return nil
}

func (s *server) awaitElevated(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "private, no-store")
	c, named, err := callerSession(r.Context())
	if err != nil {
		return err
	}
	if !named || c.TaskID == 0 {
		return db.ErrNotFound
	}
	wait := 0
	if v := r.URL.Query().Get("waitSeconds"); v != "" {
		if wait, err = strconv.Atoi(v); err != nil || wait < 0 || wait > 25 {
			return db.Invalid("waitSeconds must be 0 to 25")
		}
	}
	ctx, stop := s.Access.watchSession(r.Context())
	defer stop()
	st, err := s.Elevated.Await(ctx, c, r.PathValue("id"), time.Duration(wait)*time.Second)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, st)
	return nil
}

func (s *server) taskElevated(w http.ResponseWriter, r *http.Request) error {
	if !s.elevatedPerson(w, r) {
		return nil
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	views, err := s.Elevated.ForTask(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"commands": views, "answerable": s.answerable(r)})
	return nil
}

func (s *server) machineElevated(w http.ResponseWriter, r *http.Request) error {
	if !s.elevatedPerson(w, r) {
		return nil
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	views, err := s.Elevated.ForMachine(r.Context(), id)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"support": s.Elevated.Support(r.Context(), id), "commands": views, "answerable": s.answerable(r)})
	return nil
}

func (s *server) runElevated(w http.ResponseWriter, r *http.Request) error {
	if !s.elevatedPage(w, r) {
		return nil
	}
	id, err := pathID(r)
	if err != nil {
		return err
	}
	var in struct {
		Command  string `json:"command"`
		Root     bool   `json:"root"`
		Dir      string `json:"dir"`
		Password string `json:"password"`
	}
	if err := elevatedBody(w, r, &in); err != nil {
		return err
	}
	password := []byte(in.Password)
	defer clear(password)
	v, err := s.Elevated.Run(r.Context(), id, in.Command, elevated.Request{Root: in.Root, Dir: in.Dir}, password)
	return writeElevated(w, v, err)
}

func (s *server) decideElevated(w http.ResponseWriter, r *http.Request) error {
	if !s.elevatedPage(w, r) {
		return nil
	}
	var in struct {
		Allow    *bool  `json:"allow"`
		Password string `json:"password"`
	}
	if err := elevatedBody(w, r, &in); err != nil {
		return err
	}
	if in.Allow == nil {
		return db.Invalid("allow is required")
	}
	password := []byte(in.Password)
	defer clear(password)
	v, err := s.Elevated.Decide(r.Context(), r.PathValue("id"), *in.Allow, password)
	return writeElevated(w, v, err)
}

func (s *server) replyElevated(w http.ResponseWriter, r *http.Request) error {
	if !s.elevatedPage(w, r) {
		return nil
	}
	var in struct {
		Text   string `json:"text"`
		Hidden bool   `json:"hidden"`
	}
	if err := elevatedBody(w, r, &in); err != nil {
		return err
	}
	text := []byte(in.Text)
	defer clear(text)
	v, err := s.Elevated.Reply(r.Context(), r.PathValue("id"), text, in.Hidden)
	return writeElevated(w, v, err)
}

func (s *server) stopElevated(w http.ResponseWriter, r *http.Request) error {
	if !s.elevatedPerson(w, r) {
		return nil
	}
	v, err := s.Elevated.Stop(r.Context(), r.PathValue("id"))
	return writeElevated(w, v, err)
}

func writeElevated(w http.ResponseWriter, v elevated.View, err error) error {
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, v)
	return nil
}
