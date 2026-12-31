package db

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/flexdinesh/stage/server/internal/contract"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
)

var iconColors = []string{"slate", "cobalt", "violet", "rose", "ember", "moss", "teal"}

func validInitials(s string, limit int) bool {
	if s == "" || utf8.RuneCountInString(s) > limit {
		return false
	}
	for _, r := range s {
		if !unicode.IsGraphic(r) || unicode.IsSpace(r) {
			return false
		}
	}
	return true
}

func imageIcon(data string) contract.ProjectIcon {
	return contract.ProjectIcon{ImageKey: fmt.Sprintf("%x", sha256.Sum256([]byte(data)))}
}

// Only embedded image data can leave discovery. Never resolve a path or URL
// supplied by a workspace. Ignore an unusable icon without losing the row.
func discoveredIcon(icon *execution.WorkspaceIcon) (contract.ProjectIcon, string) {
	if icon == nil {
		return contract.ProjectIcon{}, ""
	}
	if len(icon.Image) <= 64<<10 {
		prefix, payload, _ := strings.Cut(icon.Image, ",")
		switch prefix {
		case "data:image/png;base64", "data:image/jpeg;base64", "data:image/webp;base64", "data:image/svg+xml;base64", "data:image/x-icon;base64", "data:image/vnd.microsoft.icon;base64":
			if decoded, err := base64.StdEncoding.DecodeString(payload); err == nil && len(decoded) > 0 {
				return imageIcon(icon.Image), icon.Image
			}
		}
	}
	if icon.Color == "" || (icon.Initials != "" && !validInitials(icon.Initials, 3)) {
		return contract.ProjectIcon{}, ""
	}
	color := icon.Color
	switch color {
	case "blue", "sky", "indigo":
		color = "cobalt"
	case "purple", "fuchsia":
		color = "violet"
	case "pink", "red":
		color = "rose"
	case "orange", "amber", "yellow":
		color = "ember"
	case "lime", "green":
		color = "moss"
	case "mint", "cyan", "emerald":
		color = "teal"
	}
	if !slices.Contains(iconColors, color) {
		color = "slate"
	}
	return contract.ProjectIcon{Initials: icon.Initials, Color: color}, ""
}

// WorkspaceRows is in stable connection, native ID, path order. Prefer an
// image over initials, keeping the first tie regardless of refresh timing.
func chooseIcon(current *contract.ProjectIcon, row store.StoredWorkspace) *contract.ProjectIcon {
	if !row.ConnectionActive || !row.Available || row.HarnessArchived || row.Icon == (contract.ProjectIcon{}) {
		return current
	}
	if current != nil && (current.ImageKey != "" || row.Icon.ImageKey == "") {
		return current
	}
	icon := row.Icon
	icon.ConnectionID = row.ConnectionID
	return &icon
}

// SetProjectIcon changes only the override. An empty choice restores automatic.
func (s *Store) SetProjectIcon(ctx context.Context, id int64, initials, color string, png []byte) error {
	var icon contract.ProjectIcon
	var data string
	if len(png) != 0 {
		data = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		icon = imageIcon(data)
	} else if initials != "" || color != "" {
		if !validInitials(initials, 2) || !slices.Contains(iconColors, color) {
			return Invalid("choose one or two initials and a project color")
		}
		icon = contract.ProjectIcon{Initials: initials, Color: color}
	}
	return s.e.Write(ctx, func(tx store.Tx) error {
		if err := tx.Projects().LockIdentity(ctx); err != nil {
			return err
		}
		c, err := loadCatalogScope(ctx, tx)
		if err != nil {
			return err
		}
		p, err := visibleProject(ctx, tx, c, id)
		if err != nil {
			return err
		}
		return tx.Projects().SetIcon(ctx, p.ID, icon, data)
	})
}

// iconProject loads project id with its current automatic icon. It checks
// visibility again, including connection grants, over this group's members
// only: a project list can request many distinct icons.
func iconProject(ctx context.Context, tx store.Tx, id int64) (p Project, auto *contract.ProjectIcon, err error) {
	c, err := loadCatalogScope(ctx, tx)
	if err != nil {
		return p, nil, err
	}
	canonical, err := projectID(ctx, tx, id)
	if err != nil {
		return p, nil, err
	}
	if p, err = tx.Projects().Get(ctx, canonical); err != nil {
		return p, nil, err
	}
	rows, err := tx.Projects().GroupRows(ctx, p.ID)
	if err != nil {
		return p, nil, err
	}
	rows = c.rows(rows)
	if !c.project(p, rows) {
		return p, nil, ErrNotFound
	}
	for _, row := range rows {
		auto = chooseIcon(auto, row)
	}
	return p, auto, nil
}

// ProjectIconImage returns either current image. A client may preview the
// automatic choice underneath a manual override.
func (s *Store) ProjectIconImage(ctx context.Context, id int64, key string) (string, error) {
	return read(ctx, s, func(tx store.Tx) (string, error) {
		p, auto, err := iconProject(ctx, tx, id)
		switch {
		case err != nil:
			return "", err
		case key == "":
			return "", ErrNotFound
		case p.Icon.ImageKey == key:
			return tx.Projects().IconImage(ctx, p.ID, key, 0)
		case auto == nil || auto.ImageKey != key:
			return "", ErrNotFound
		}
		return tx.Projects().IconImage(ctx, p.ID, key, auto.ConnectionID)
	})
}

// ProjectIconView is a project's displayed icon: Image (a data URL) when it
// has one, over the initials and color that stand in for it.
type ProjectIconView struct {
	Image, Initials, Color string
}

// ProjectIcon resolves what the app shows for project id: the override, then
// the automatic icon, then its first letter on a stable color (defaultIcon
// in packages/app/src/components/ProjectIcon.tsx).
func (s *Store) ProjectIcon(ctx context.Context, id int64) (ProjectIconView, error) {
	return read(ctx, s, func(tx store.Tx) (ProjectIconView, error) {
		p, auto, err := iconProject(ctx, tx, id)
		if err != nil {
			return ProjectIconView{}, err
		}
		icon := p.Icon
		if icon == (contract.ProjectIcon{}) && auto != nil {
			icon = *auto
		}
		view := ProjectIconView{Initials: icon.Initials, Color: icon.Color}
		if view.Initials == "" {
			view.Initials = "?"
			for _, r := range strings.TrimSpace(p.Title) {
				view.Initials = string(unicode.ToUpper(r))
				break
			}
		}
		if view.Color == "" {
			view.Color = iconColors[p.ID%int64(len(iconColors))]
		}
		if icon.ImageKey != "" {
			view.Image, err = tx.Projects().IconImage(ctx, p.ID, icon.ImageKey, icon.ConnectionID)
		}
		return view, err
	})
}
