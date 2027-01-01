package api

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentctx"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/guard"
	"github.com/flexdinesh/stage/server/internal/principal"
	"github.com/flexdinesh/stage/server/internal/secretuse"
	"github.com/google/uuid"
)

const secretPath = "/api/tasks/{id}/attempts/{attempt}/secret-requests"

// Browser authentication is narrower than humanRoute (which includes CLI).
// Personal mode trusts only the local account, never a LAN Host or proxy.
func (s *server) secretOwner(r *http.Request) func(context.Context) bool {
	if !humanCaller(r) || !guard.PrivatePeer(r) || len(r.Header.Values(agentctx.CallerHeader)) != 0 ||
		len(r.Header.Values(principal.ToolTransportHeader)) != 0 || len(r.Header.Values(principal.AgentCredentialHeader)) != 0 ||
		len(r.Header.Values("Authorization")) != 0 || gatewayCheck(r.Context()) != nil {
		return nil
	}
	if a := s.Access; a != nil {
		c, ok := credentialFrom(r.Context())
		if !ok || c.identity.Session.Audience != store.SessionBrowser || !guard.CanonicalBrowser(r, a.origin, a.host) {
			return nil
		}
		return func(ctx context.Context) bool {
			id, err := a.service.Authenticate(ctx, c.token, store.SessionBrowser, false)
			return err == nil && id.Account.ID == c.identity.Account.ID && id.Session.ID == c.identity.Session.ID
		}
	}
	local := func(context.Context) bool { return true }
	if guard.Unix(r) {
		// The desktop bridge verifies the page, strips Origin and stamps
		// Stage-Desktop. The private socket is the trust boundary, not the header.
		addr, _ := r.Context().Value(http.LocalAddrContextKey).(*net.UnixAddr)
		if addr != nil && r.Host == "stage.invalid" && len(r.Header.Values("Origin")) == 0 &&
			len(r.Header.Values(DesktopHeader)) == 1 && desktopScheme.MatchString(r.Header.Get(DesktopHeader)) {
			for _, l := range s.Config.Listen {
				if l.Private && l.Network == "unix" && l.Address == addr.Name {
					return local
				}
			}
		}
		return nil
	}
	addr, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	if !ok || !addr.IP.IsLoopback() || len(r.Header.Values("Sec-Fetch-Site")) != 1 {
		return nil
	}
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || port != strconv.Itoa(addr.Port) || host != "localhost" && !addr.IP.Equal(net.ParseIP(host)) {
		return nil
	}
	if !guard.CanonicalBrowser(r, "http://"+r.Host, r.Host) || r.Header.Get("Sec-Fetch-Site") != "same-origin" {
		return nil
	}
	return local
}

// Decode directly, outside generic request replay. Reject duplicate keys,
// invalid Unicode, nulls, unknown fields, case aliases and trailing JSON.
// Never return parser diagnostics or the offending input.
func secretBody(w http.ResponseWriter, r *http.Request, out any) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mt != "application/json" || len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Encoding") != "" {
		return false
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	defer clear(data)
	if err != nil {
		return false
	}
	dec := jsontext.NewDecoder(bytes.NewReader(data))
	for {
		t, err := dec.ReadToken()
		if err == io.EOF {
			break
		}
		if err != nil || t.Kind() == 'n' {
			return false
		}
	}
	return json.Unmarshal(data, out, json.RejectUnknownMembers(true)) == nil
}

func secretUUID(s string) (uuid.UUID, bool) {
	id, err := uuid.Parse(s)
	return id, err == nil && id != uuid.Nil && id.String() == s
}

func secretResult(w http.ResponseWriter, result any, err error) error {
	switch {
	case err == nil:
		writeJSON(w, 200, result)
	case errors.Is(err, secretuse.ErrInvalid):
		accessError(w, 400, "secret_invalid", "Invalid private request.")
	case errors.Is(err, secretuse.ErrCommand):
		accessError(w, 409, "secret_command_unavailable", "This exact command is not enabled.")
	case errors.Is(err, db.ErrSecretBusy), errors.Is(err, secretuse.ErrBusy):
		accessError(w, 409, "secret_busy", "This run has an open request or reached its limit.")
	case errors.Is(err, secretuse.ErrConflict), errors.Is(err, db.ErrSecretConflict):
		accessError(w, 409, "secret_conflict", "The request changed or was already decided.")
	case errors.Is(err, secretuse.ErrVaultLocked):
		accessError(w, 409, "secret_vault_locked", "Saved input is locked.")
	case errors.Is(err, secretuse.ErrUnavailable):
		accessError(w, 409, "secret_unavailable", "The requested private operation is unavailable for this run.")
	case errors.Is(err, db.ErrNotFound), errors.Is(err, db.ErrStartDenied), errors.Is(err, db.ErrNoTeamScope):
		accessError(w, 404, "session_unavailable", "This session is not available.")
	default:
		accessError(w, 503, "secret_uncertain", "Status unavailable. Check the receipt before taking further action.")
	}
	return nil
}

func (s *server) secrets(w http.ResponseWriter, r *http.Request) error {
	w.Header().Set("Cache-Control", "private, no-store")
	invalid := func() error { return secretResult(w, nil, secretuse.ErrInvalid) }
	id, err := pathID(r)
	n, parseErr := strconv.Atoi(r.PathValue("attempt"))
	if err != nil || parseErr != nil || n < 1 || strconv.Itoa(n) != r.PathValue("attempt") {
		return invalid()
	}
	vault := r.Pattern == "GET "+secretPath+"/vault" || r.Pattern == "POST "+secretPath+"/vault"
	owner := vault || r.Pattern == "GET "+secretPath+"/reviews" || r.Pattern == "POST "+secretPath+"/{ref}/decision"
	var caller *db.SessionRef
	var live func(context.Context) bool
	if owner {
		live = s.secretOwner(r)
		if live == nil {
			accessError(w, 403, "secret_owner_required", "Review in the owning Stage browser or local desktop.")
			return nil
		}
	} else {
		ref, owns, err := s.callerOwns(r, id)
		if err != nil || !owns || len(r.Header.Values(agentctx.CallerHeader)) != 1 {
			return secretResult(w, nil, db.ErrSessionUnavailable)
		}
		caller = ref
	}
	if s.Secrets == nil {
		return secretResult(w, nil, secretuse.ErrUnavailable)
	}
	ctx := r.Context()
	session, err := s.Secrets.Open(ctx, id, n, caller)
	if err != nil {
		return secretResult(w, nil, err)
	}
	if r.URL.RawQuery != "" && r.Pattern != "GET "+secretPath+"/{ref}" || r.Method == "GET" && r.ContentLength != 0 {
		return invalid()
	}
	if vault {
		if !session.LocalConsumer() {
			return secretResult(w, nil, secretuse.ErrUnavailable)
		}
		var change *secretuse.VaultChange
		if r.Method == http.MethodPost {
			if ok, _ := session.Support(ctx); !ok {
				return secretResult(w, nil, secretuse.ErrUnavailable)
			}
			change = new(secretuse.VaultChange)
			if !secretBody(w, r, change) {
				return invalid()
			}
		}
		list, err := session.Vault(ctx, change, live)
		return secretResult(w, list, err)
	}
	if r.Pattern == "GET "+secretPath+"/support" {
		available, code := session.Support(ctx)
		return secretResult(w, map[string]any{"available": available, "code": code}, nil)
	}
	if r.Pattern == "GET "+secretPath+"/reviews" {
		list, available, err := session.Reviews(ctx)
		return secretResult(w, map[string]any{"reviews": list, "available": available}, err)
	}
	if r.Pattern == "POST "+secretPath {
		var input secretuse.Request
		if !secretBody(w, r, &input) {
			return invalid()
		}
		result, err := session.Request(ctx, input)
		return secretResult(w, result, err)
	}
	ref, ok := secretUUID(r.PathValue("ref"))
	if !ok {
		return invalid()
	}
	switch r.Pattern {
	case "GET " + secretPath + "/{ref}":
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(q) > 1 || len(q) != 0 && len(q["waitSeconds"]) != 1 {
			return invalid()
		}
		wait := 0
		if len(q) > 0 {
			wait, err = strconv.Atoi(q.Get("waitSeconds"))
			if err != nil || wait < 0 || wait > 25 {
				return invalid()
			}
		}
		ctx, stop := s.Access.watchSession(ctx)
		defer stop()
		result, err := waitSecret(ctx, session, ref, time.Duration(wait)*time.Second)
		return secretResult(w, result, err)
	case "POST " + secretPath + "/{ref}/propose":
		var input struct {
			Command secretuse.Command `json:"command"`
		}
		if !secretBody(w, r, &input) {
			return invalid()
		}
		result, err := session.Propose(ctx, ref, input.Command)
		return secretResult(w, result, err)
	case "POST " + secretPath + "/{ref}/decision":
		if err := session.CheckDecision(ctx, ref); err != nil {
			return secretResult(w, nil, err)
		}
		var input struct {
			Revision string                `json:"revision"`
			Decision string                `json:"decision"`
			Allow    *bool                 `json:"allow"`
			Value    *string               `json:"value"`
			Save     *string               `json:"save"`
			Saved    *secretuse.SavedEntry `json:"saved"`
		}
		if !secretBody(w, r, &input) || input.Allow == nil {
			return invalid()
		}
		revision, ok := secretUUID(input.Revision)
		decision, valid := secretUUID(input.Decision)
		if !ok || !valid {
			return invalid()
		}
		var value []byte
		if input.Value != nil {
			value = []byte(*input.Value)
		}
		result, err := session.Decide(ctx, ref, revision, decision, *input.Allow, secretuse.DecisionInput{Value: value, Save: input.Save, Saved: input.Saved}, live)
		return secretResult(w, result, err)
	}
	return invalid()
}

func waitSecret(ctx context.Context, session secretuse.Session, ref uuid.UUID, wait time.Duration) (secretuse.Status, error) {
	initial, err := session.Status(ctx, ref)
	if err != nil || wait == 0 || initial.State != secretuse.Pending && initial.State != secretuse.Approval && initial.State != secretuse.Running {
		return initial, err
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return secretuse.Status{}, ctx.Err()
		case <-timer.C:
			return session.Status(ctx, ref)
		case <-tick.C:
			now, err := session.Status(ctx, ref)
			if err != nil || now.State != initial.State {
				return now, err
			}
		}
	}
}
