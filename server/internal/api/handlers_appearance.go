package api

import (
	"context"
	"net/http"

	"github.com/flexdinesh/stage/server/internal/appicon"
	"github.com/flexdinesh/stage/server/internal/buildinfo"
	"github.com/flexdinesh/stage/server/internal/config"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/principal"
)

// DevServer reports a development server: the stage-dev build or
// STAGE_ENV=dev. Its default app icon is Lemon with a DEV badge.
func DevServer(cfg config.Config) bool {
	return buildinfo.Identity == "stage-dev" || cfg.Getenv("STAGE_ENV") == "dev"
}

// LoadAppIcon resolves the stored app icon against the local machine's
// label, with the app name suffix: what the public icon files, the manifest
// and the page's title draw.
func LoadAppIcon(store *db.Store, dev bool) func(context.Context) (appicon.Icon, error) {
	return func(ctx context.Context) (appicon.Icon, error) {
		icon, _, _, err := loadAppIcon(ctx, store, dev)
		return icon, err
	}
}

func loadAppIcon(ctx context.Context, store *db.Store, dev bool) (appicon.Icon, appicon.Settings, string, error) {
	row, err := store.GetAppIcon(ctx)
	if err != nil {
		return appicon.Icon{}, appicon.Settings{}, "", err
	}
	m, err := store.GetMachine(ctx, db.LocalMachine)
	if err != nil {
		return appicon.Icon{}, appicon.Settings{}, "", err
	}
	suffix, err := store.GetAppNameSuffix(ctx)
	if err != nil {
		return appicon.Icon{}, appicon.Settings{}, "", err
	}
	settings := appicon.Settings{Style: appicon.Style(row.Style), Color: row.Color, Initials: row.Initials}
	icon := appicon.Resolve(settings, m.Label, dev)
	icon.Suffix = suffix
	return icon, settings, m.Label, nil
}

// LoadAppName is the app name ("Stage", or "Stage · <suffix>"), for the
// page's title.
func LoadAppName(store *db.Store, dev bool) func(context.Context) (string, error) {
	load := LoadAppIcon(store, dev)
	return func(ctx context.Context) (string, error) {
		icon, err := load(ctx)
		return icon.Name(), err
	}
}

// appIconJSON is GET/PUT /api/appearance/icon: the stored choice, what it
// draws, and what the Settings panel offers.
type appIconJSON struct {
	appicon.Settings
	// AutoInitials derive from the machine label (initials "").
	AutoInitials string `json:"autoInitials"`
	// Drawn is what the icon draws now (the default resolved).
	Drawn drawnJSON `json:"drawn"`
	// DefaultDrawn is what the default style draws on this server (Lemon
	// with a DEV badge on a development server), for previews.
	DefaultDrawn drawnJSON `json:"defaultDrawn"`
	Customized   bool      `json:"customized"`
	// Label is the local machine's label: what blank initials derive from,
	// and the suggested app name suffix.
	Label string `json:"label"`
	// NameSuffix is the optional app name suffix ("" when unset).
	NameSuffix string `json:"nameSuffix"`
	// Name is the app name: "Stage", or "Stage · <suffix>".
	Name    string           `json:"name"`
	Version string           `json:"version"`
	CanEdit bool             `json:"canEdit"`
	Styles  []appicon.Style  `json:"styles"`
	Palette []appicon.Swatch `json:"palette"`
}

type drawnJSON struct {
	Style    appicon.Style `json:"style"`
	Color    string        `json:"color"`
	Initials string        `json:"initials"`
}

func drawn(ic appicon.Icon) drawnJSON {
	return drawnJSON{Style: ic.Style, Color: ic.Swatch.ID, Initials: ic.Initials}
}

func (s *server) appIconResponse(w http.ResponseWriter, r *http.Request) error {
	dev := DevServer(s.Config)
	icon, settings, label, err := loadAppIcon(r.Context(), s.Store, dev)
	if err != nil {
		return err
	}
	out := appIconJSON{
		Settings: settings, AutoInitials: appicon.Initials(label),
		Customized: icon.Customized, Label: label, NameSuffix: icon.Suffix, Name: icon.Name(), Version: icon.Version(),
		CanEdit: s.canEditAppIcon(r), Styles: appicon.Styles, Palette: appicon.Palette,
		Drawn: drawn(icon), DefaultDrawn: drawn(appicon.Resolve(appicon.Settings{Style: appicon.StyleDefault}, label, dev)),
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// canEditAppIcon: anyone on a personal server; an admin on a shared one.
func (s *server) canEditAppIcon(r *http.Request) bool {
	if s.Access == nil {
		return true
	}
	actor, _ := principal.From(r.Context())
	return actor.Kind == principal.Admin
}

func (s *server) getAppIcon(w http.ResponseWriter, r *http.Request) error {
	return s.appIconResponse(w, r)
}

// putAppIcon: body {"style", "color", "initials"}; initials "" derive from
// the machine label. Admin-only on a shared server (adminRoute).
func (s *server) putAppIcon(w http.ResponseWriter, r *http.Request) error {
	var body appicon.Settings
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	settings, err := body.Normalize()
	if err != nil {
		return db.Invalid("%s", err.Error())
	}
	if _, err := s.Store.SetAppIcon(r.Context(), db.AppIcon{Style: string(settings.Style), Color: settings.Color, Initials: settings.Initials}); err != nil {
		return err
	}
	return s.appIconResponse(w, r)
}

// putAppName: body {"suffix"}; "" names the app plain "Stage". Admin-only on
// a shared server (adminRoute). Answers like GET /api/appearance/icon.
func (s *server) putAppName(w http.ResponseWriter, r *http.Request) error {
	var body struct {
		Suffix string `json:"suffix"`
	}
	if err := decodeStrict(r, &body); err != nil {
		return err
	}
	suffix, err := appicon.NormalizeSuffix(body.Suffix)
	if err != nil {
		return db.Invalid("%s", err.Error())
	}
	if _, err := s.Store.SetAppNameSuffix(r.Context(), suffix); err != nil {
		return err
	}
	return s.appIconResponse(w, r)
}
