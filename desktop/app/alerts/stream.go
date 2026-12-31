package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/flexdinesh/stage/desktop/app/target"
)

// streamPath is the server's notification stream (docs/api.md).
const streamPath = "/api/notifications/stream"

// errNoStream: the server has no notification stream (404, an older
// server).
var errNoStream = errors.New("server has no " + streamPath)

// ErrAccessEnded means this target no longer grants access to its inbox.
var ErrAccessEnded = errors.New("notification stream access ended")

// ErrTeamEnded means the signed-in account is no longer a member of the
// stream's team (Teams v1): its team scope ends, the sign-in stays.
var ErrTeamEnded = errors.New("notification stream team ended")

// errTeamRequired: the account has several teams (or a past removal) and
// no team is selected; the stream waits for a selection.
var errTeamRequired = errors.New("the account must select a team")

// openStream GETs the notification stream of t (over the socket, or TCP
// to a remote, with t's Host and no Origin), sending Last-Event-ID when
// lastID is set and the session's team as teamId. No client timeout: ctx
// ends it. The caller closes the body.
func openStream(ctx context.Context, t target.Target, lastID string, session Session) (io.ReadCloser, error) {
	tr := t.Transport()
	tr.DisableKeepAlives = true
	tr.ResponseHeaderTimeout = 30 * time.Second
	path := streamPath
	if session.Team != 0 {
		path += "?teamId=" + strconv.FormatInt(session.Team, 10)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.BaseURL()+path, nil)
	if err != nil {
		return nil, err
	}
	req.Host = t.Host()
	req.Header.Set("Accept", "text/event-stream")
	if lastID != "" {
		req.Header.Set("Last-Event-ID", lastID)
	}
	if session.Prepare != nil {
		if err := session.Prepare(req); err != nil {
			return nil, err
		}
	}
	client := &http.Client{Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	switch {
	case res.StatusCode == http.StatusForbidden && session.Team != 0 && errorCode(res) == "team_forbidden":
		return nil, ErrTeamEnded
	case res.StatusCode == http.StatusBadRequest && errorCode(res) == "team_required":
		return nil, errTeamRequired
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		res.Body.Close()
		return nil, ErrAccessEnded
	case res.StatusCode == http.StatusNotFound:
		res.Body.Close()
		return nil, errNoStream
	case res.StatusCode != http.StatusOK:
		res.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", streamPath, res.Status)
	}
	return res.Body, nil
}

// maxIconBytes bounds a project icon (the server draws it at 192px).
const maxIconBytes = 1 << 20

// fetchProjectIcon GETs project id's icon as a PNG from t, as the stream's
// sign-in and team.
func fetchProjectIcon(ctx context.Context, t target.Target, id int64, session Session) ([]byte, error) {
	tr := t.Transport()
	tr.DisableKeepAlives = true
	path := "/api/projects/" + strconv.FormatInt(id, 10) + "/icon.png"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.BaseURL()+path, nil)
	if err != nil {
		return nil, err
	}
	req.Host = t.Host()
	if session.Team != 0 {
		req.Header.Set("Stage-Team-Id", strconv.FormatInt(session.Team, 10))
	}
	if session.Prepare != nil {
		if err := session.Prepare(req); err != nil {
			return nil, err
		}
	}
	client := &http.Client{Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "image/png" {
		return nil, fmt.Errorf("GET %s: %s", path, res.Status)
	}
	image, err := io.ReadAll(io.LimitReader(res.Body, maxIconBytes+1))
	if err == nil && len(image) > maxIconBytes {
		err = fmt.Errorf("GET %s: larger than %d bytes", path, maxIconBytes)
	}
	if err != nil {
		return nil, err
	}
	return image, nil
}

// errorCode reads a Stage error body's code and closes the body.
func errorCode(res *http.Response) string {
	defer res.Body.Close()
	var body struct {
		Code string `json:"code"`
	}
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<16)).Decode(&body)
	return body.Code
}
