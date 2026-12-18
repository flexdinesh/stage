package cli

import (
	"encoding/json"
	"io"
	"strings"
	"time"

	"github.com/flexdinesh/stage/server/internal/client"
)

type openCodeStatus struct {
	ConnectionID      int64      `json:"connectionId"`
	State             string     `json:"state"` // unconfigured | connected | unavailable | rejected
	Reason            string     `json:"reason,omitempty"`
	CheckedAt         *time.Time `json:"checkedAt,omitempty"`
	Endpoint          string     `json:"endpoint"`
	BrowserEndpoint   string     `json:"browserEndpoint"`
	WebClient         string     `json:"webClient"`
	HasCredentials    bool       `json:"hasCredentials"`
	EnvironmentFields []string   `json:"environmentFields"`
	Auth              string     `json:"auth"` // none | local | paired | basic
	ExpiresAt         *time.Time `json:"expiresAt,omitempty"`
	Local             struct {
		Available bool   `json:"available"`
		URL       string `json:"url"`
		Version   string `json:"version"`
		Reason    string `json:"reason"` // "" | missing | invalid | unreachable | environment
	} `json:"local"`
}

// The OpenCode status panel of `stage harness opencode`.
func init() {
	statusPrinters["opencode"] = func(w io.Writer, st client.HarnessStatus, cli string) error {
		var s openCodeStatus
		if err := json.Unmarshal(st.Details, &s); err != nil {
			return err
		}
		printOpenCodeStatus(w, s, cli)
		return nil
	}
}

func printOpenCodeStatus(w io.Writer, s openCodeStatus, cli string) {
	if s.State == "unconfigured" {
		Line(w, ToneWarn, "opencode %s", ToneWarn.Paint("not connected"))
	} else {
		t := StateTone(s.State)
		Line(w, t, "opencode %s at %s %s", t.Paint(s.State), s.Endpoint, Dim("("+openCodeAuth(s.Auth)+")"))
	}
	if s.BrowserEndpoint != "" {
		KV(w, "browser", "%s", s.BrowserEndpoint)
	}
	if s.WebClient != "" {
		KV(w, "web", "%s", s.WebClient)
	}
	if len(s.EnvironmentFields) > 0 {
		KV(w, "managed", "by the server environment: %s", strings.Join(s.EnvironmentFields, ", "))
	}
	if s.ExpiresAt != nil {
		KV(w, "token", "expires %s %s", s.ExpiresAt.Local().Format(time.RFC3339), Dim("(renewed automatically)"))
	}
	switch l := s.Local; {
	case l.Available:
		KV(w, "local", "OpenCode %s at %s", l.Version, l.URL)
	case l.Reason == "missing":
		KV(w, "local", "%s", Dim("no OpenCode service registered on the server's machine"))
	case l.Reason == "invalid":
		KV(w, "local", "%s", ToneWarn.Paint("the OpenCode service file on the server's machine is invalid"))
	case l.Reason == "unreachable":
		KV(w, "local", "OpenCode registered at %s %s", l.URL, ToneWarn.Paint("is not answering"))
	}
	if s.Reason != "" && s.State != "connected" {
		KV(w, "error", "%s", ToneBad.Paint(s.Reason))
	}
	pair := []Step{
		{"opencode pair", "on the OpenCode host"},
		{cli + " harness opencode run pair link=LINK", "with the link it prints"},
	}
	switch {
	case s.State == "unconfigured" && s.Local.Available:
		NextSteps(w,
			Step{cli + " harness opencode run connect-local", "connect the local OpenCode"},
			Step{cli + " harness opencode run pair link=LINK", "or pair a remote service"})
	case s.State == "unconfigured", s.State == "rejected" && s.Auth == "paired":
		NextSteps(w, pair...)
	case s.State == "rejected" && s.Auth == "local":
		NextSteps(w, Step{cli + " harness opencode run connect-local", ""})
	case s.State == "rejected":
		NextSteps(w, Step{cli + " harness opencode run pair link=LINK", "or update the OpenCode credentials in Settings"})
	}
}

func openCodeAuth(a string) string {
	switch a {
	case "local":
		return "the server machine's service"
	case "paired":
		return "paired"
	case "basic":
		return "basic credentials"
	}
	return "no credentials"
}
