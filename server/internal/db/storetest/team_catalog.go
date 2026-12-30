package storetest

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/db/store"
	"github.com/flexdinesh/stage/server/internal/execution"
	"github.com/flexdinesh/stage/server/internal/harness"
)

func init() {
	register("TeamCatalogIdentity", caseTeamCatalogIdentity)
	register("TeamCatalogViews", caseTeamCatalogViews)
	register("TeamProjectIcons", caseTeamProjectIcons)
	register("TeamCatalogGroupEdits", caseTeamCatalogGroupEdits)
	register("TeamCatalogSnippets", caseTeamCatalogSnippets)
	register("TeamCatalogDefaultConnection", caseTeamCatalogDefaultConnection)
}

// An override belongs to the project across refreshes. Automatic artwork
// belongs to a visible member, even if a caller already knows the image key.
func caseTeamProjectIcons(t *testing.T, open Factory) {
	w := newTeamCatalog(t, open)
	laptop := identityWorkspace("repo", "/src/app", nil)
	laptop.Icon = &execution.WorkspaceIcon{Initials: "ST", Color: "blue"}
	id := refreshGroupWorkspaces(t, w.s, t.Context(), w.laptopConn, laptop)["repo"]
	desktop := identityWorkspace("clone", "/home/carol/app", nil)
	desktop.Icon = &execution.WorkspaceIcon{Image: "data:image/svg+xml;base64,PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciLz4="}
	refreshGroupWorkspaces(t, w.s, t.Context(), w.desktopConn, desktop)
	group := func() db.ProjectGroup {
		t.Helper()
		g, err := w.s.GetProjectGroup(w.aliceCtx, id)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	auto := group().AutomaticIcon
	if auto == nil || auto.ConnectionID != w.desktopConn || auto.ImageKey == "" {
		t.Fatalf("expected the visible image before initials: %+v", auto)
	}
	if got, err := w.s.ProjectIconImage(w.aliceCtx, id, auto.ImageKey); err != nil || got != desktop.Icon.Image {
		t.Fatalf("image read: %q, %v", got, err)
	}
	if err := w.s.SetProjectIcon(w.redCtx, id, "R", "rose", nil); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("cross-team edit: %v", err)
	}
	w.usable(w.laptopConn)
	if got := group().AutomaticIcon; got == nil || got.Initials != "ST" || got.ConnectionID != w.laptopConn {
		t.Fatalf("restricted viewer got %+v", got)
	}
	if _, err := w.s.ProjectIconImage(w.aliceCtx, id, auto.ImageKey); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("hidden artwork: %v", err)
	}
	if err := w.s.SetProjectIcon(w.aliceCtx, id, "A", "rose", nil); err != nil {
		t.Fatal(err)
	}
	laptop.Icon.Initials = "BB"
	refreshGroupWorkspaces(t, w.s, t.Context(), w.laptopConn, laptop)
	if g := group(); g.Icon == nil || g.Icon.Initials != "A" || g.AutomaticIcon == nil || g.AutomaticIcon.Initials != "BB" {
		t.Fatalf("refresh lost override or stale discovery: %+v", g)
	}
	if err := w.s.SetProjectIcon(w.aliceCtx, id, "", "", nil); err != nil {
		t.Fatal(err)
	}
	if g := group(); g.Icon != nil || g.AutomaticIcon == nil || g.AutomaticIcon.Initials != "BB" {
		t.Fatalf("reset: %+v", g)
	}
	w.usable(w.laptopConn, w.desktopConn)
	refreshGroupWorkspaces(t, w.s, t.Context(), w.desktopConn)
	if _, err := w.s.ProjectIconImage(w.aliceCtx, id, auto.ImageKey); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("missing member retained artwork: %v", err)
	}
}

// teamCatalog is two teams: Blue (the default team: the owner, Alice and
// Carol) with Alice's laptop and Carol's desktop, and Red (Bob) with one
// device registered for Red. Every registration has a t3 connection.
type teamCatalog struct {
	s                                  *db.Store
	e                                  store.Engine
	blue, red                          int64
	owner, alice, bob, carol           int64
	laptop, desktop, redBox            int64
	laptopConn, desktopConn, redConn   int64
	use                                atomic.Pointer[db.Usable]
	blueCtx, aliceCtx, redCtx, carolCx context.Context
}

func newTeamCatalog(t *testing.T, open Factory) *teamCatalog {
	t.Helper()
	w := &teamCatalog{e: open(t)}
	w.s = db.NewStore(w.e)
	ctx := t.Context()
	claimTeams(t, w.s)
	w.blue, w.owner = defaultTeam(t, w.s).ID, 1
	w.alice = insertMember(t, w.s, "alice@example.test")
	w.carol = insertMember(t, w.s, "carol@example.test")
	w.bob = insertMember(t, w.s, "bob@example.test")
	putMembership(t, w.s, w.blue, w.alice, store.TeamMember, store.MembershipActive)
	putMembership(t, w.s, w.blue, w.carol, store.TeamMember, store.MembershipActive)
	w.red = otherTeam(t, w.s)
	putMembership(t, w.s, w.red, w.bob, store.TeamMember, store.MembershipActive)
	// One physical device serves both teams through two registrations
	// (ADR 0033 "One device, many teams"); same fingerprint, distinct rows.
	fp := "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	w.laptop = join(t, w.s, ctx, "laptop", fp).MachineID
	w.desktop = join(t, w.s, ctx, "desktop", "").MachineID
	w.redBox = join(t, w.s, ctx, "laptop for red", "").MachineID
	mustScopes(t, w.e, func(r store.TeamScopes) error {
		if err := r.SetRegistration(ctx, w.laptop, w.blue, w.alice); err != nil {
			return err
		}
		if err := r.SetRegistration(ctx, w.desktop, w.blue, w.carol); err != nil {
			return err
		}
		return r.SetRegistration(ctx, w.redBox, w.red, w.bob)
	})
	w.laptopConn = groupConnection(t, w.s, ctx, w.laptop, "t3")
	w.desktopConn = groupConnection(t, w.s, ctx, w.desktop, "t3")
	w.redConn = groupConnection(t, w.s, ctx, w.redBox, "t3")
	all := db.AllConnections()
	w.use.Store(&all)
	bind := func(team, account int64) context.Context {
		return db.WithConnectionUse(as(team, account), func(context.Context, db.ResourceTx) (db.Usable, error) { return *w.use.Load(), nil })
	}
	w.blueCtx, w.aliceCtx, w.carolCx, w.redCtx = bind(w.blue, w.owner), bind(w.blue, w.alice), bind(w.blue, w.carol), bind(w.red, w.bob)
	return w
}

// usable makes the bound callers' connection use exactly ids.
func (w *teamCatalog) usable(ids ...int64) {
	u := db.UsableConnections(ids...)
	w.use.Store(&u)
}

func some[T any](v T) store.Optional[T] { return store.Optional[T]{Set: true, V: v} }

func groupIDs(gs []db.ProjectGroup) map[int64]db.ProjectGroup {
	out := map[int64]db.ProjectGroup{}
	for _, g := range gs {
		out[g.ID] = g
	}
	return out
}

func projectTeam(t *testing.T, e store.Engine, project int64) int64 {
	t.Helper()
	var team int64
	mustScopes(t, e, func(r store.TeamScopes) error {
		var err error
		team, err = r.ProjectTeam(t.Context(), project)
		return err
	})
	return team
}

// Identity and grouping never cross teams: identical remotes, native IDs and
// paths in two teams stay separate, while one repository on two machines of
// a team groups once, in that team.
func caseTeamCatalogIdentity(t *testing.T, open Factory) {
	w := newTeamCatalog(t, open)
	ctx := t.Context()
	repo := identityWorkspace("repo", "/src/app", nil)
	laptop := refreshGroupWorkspaces(t, w.s, ctx, w.laptopConn, repo)
	desktop := refreshGroupWorkspaces(t, w.s, ctx, w.desktopConn, identityWorkspace("clone", "/home/carol/app", nil))
	red := refreshGroupWorkspaces(t, w.s, ctx, w.redConn, repo)
	if laptop["repo"] == 0 || laptop["repo"] != desktop["clone"] {
		t.Fatalf("one repository on two Blue machines did not group once: %v %v", laptop, desktop)
	}
	if red["repo"] == laptop["repo"] {
		t.Fatalf("identical remote, native ID and path grouped across teams: %v %v", red, laptop)
	}
	if got := projectTeam(t, w.e, laptop["repo"]); got != w.blue {
		t.Fatalf("Blue group placed in team %d", got)
	}
	if got := projectTeam(t, w.e, red["repo"]); got != w.red {
		t.Fatalf("Red group placed in team %d, want %d", got, w.red)
	}
	// Two registrations of one device keep distinct catalog rows and exact
	// selectors for an identical native ID and path.
	blueRows, err := w.s.Workspaces(ctx, w.laptopConn)
	if err != nil {
		t.Fatal(err)
	}
	redRows, err := w.s.Workspaces(ctx, w.redConn)
	if err != nil {
		t.Fatal(err)
	}
	if len(blueRows) != 1 || len(redRows) != 1 || blueRows[0].WorkspaceID == redRows[0].WorkspaceID ||
		blueRows[0].WorkspaceID != db.WorkspaceID(w.laptopConn, "repo", "/src/app") {
		t.Fatalf("rows per registration = %+v / %+v", blueRows, redRows)
	}
	// Resolution candidates never name another team's project.
	for _, row := range append(blueRows, redRows...) {
		for _, c := range row.Resolution.Candidates {
			if c == red["repo"] && row.ConnectionID != w.redConn || c == laptop["repo"] && row.ConnectionID == w.redConn {
				t.Fatalf("cross-team candidate on %+v", row)
			}
		}
	}
	// Harness settings stay under each registration and kind.
	if err := w.s.SaveHarnessSettings(ctx, w.laptop, "t3", json.RawMessage(`{"url":"blue"}`)); err != nil {
		t.Fatal(err)
	}
	if err := w.s.SaveHarnessSettings(ctx, w.redBox, "t3", json.RawMessage(`{"url":"red"}`)); err != nil {
		t.Fatal(err)
	}
	blue, err := w.s.HarnessSettings(ctx, w.laptop, "t3")
	if err != nil {
		t.Fatal(err)
	}
	redSettings, err := w.s.HarnessSettings(ctx, w.redBox, "t3")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(blue), "blue") || !strings.Contains(string(redSettings), "red") {
		t.Fatalf("settings per registration = %v / %v", blue, redSettings)
	}
}

// Team members see the team's projects, but only rows, bindings and
// destinations on connections they may use; a discovered group nobody
// references stays hidden until the viewer can use one of its members.
func caseTeamCatalogViews(t *testing.T, open Factory) {
	w := newTeamCatalog(t, open)
	ctx := t.Context()
	shared := refreshGroupWorkspaces(t, w.s, ctx, w.laptopConn, identityWorkspace("shared", "/src/shared", nil),
		execution.WorkspaceInfo{ID: "private", Title: "Secret plans", WorkspaceRoot: "/home/alice/secret"})
	desk := refreshGroupWorkspaces(t, w.s, ctx, w.desktopConn, identityWorkspace("clone", "/home/carol/shared", nil))
	red := refreshGroupWorkspaces(t, w.s, ctx, w.redConn, identityWorkspace("shared", "/src/shared", nil))
	manual, err := w.s.InsertProject(w.blueCtx, db.Project{Title: "Manual"})
	if err != nil {
		t.Fatal(err)
	}
	if projectTeam(t, w.e, manual.ID) != w.blue {
		t.Fatal("manual project not created in the request's team")
	}
	redManual, err := w.s.InsertProject(w.redCtx, db.Project{Title: "Red manual"})
	if err != nil {
		t.Fatal(err)
	}
	if projectTeam(t, w.e, redManual.ID) != w.red {
		t.Fatal("Red manual project not created in Red")
	}

	// Carol can use only her desktop: the shared group shows her member
	// only, Alice's private folder group is hidden, Red is absent.
	w.usable(w.desktopConn)
	groups, err := w.s.ListProjectGroups(w.carolCx, "")
	if err != nil {
		t.Fatal(err)
	}
	byID := groupIDs(groups)
	g, ok := byID[desk["clone"]]
	if !ok || len(g.Members) != 1 || g.Members[0].ConnectionID != w.desktopConn || g.State != "current" {
		t.Fatalf("shared group for Carol = %+v (groups %v)", g, byID)
	}
	if _, ok := byID[shared["private"]]; ok {
		t.Fatal("unused discovered group on Alice's laptop visible to Carol")
	}
	if _, ok := byID[manual.ID]; !ok {
		t.Fatal("manual project hidden from a team member")
	}
	if _, ok := byID[red["shared"]]; ok {
		t.Fatal("Red group visible in Blue")
	}
	if _, ok := byID[redManual.ID]; ok {
		t.Fatal("Red project visible in Blue")
	}
	if _, err := w.s.GetProjectGroup(w.carolCx, shared["private"]); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("hidden group direct read = %v", err)
	}
	if _, err := w.s.GetProject(w.carolCx, redManual.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Red project from Blue = %v", err)
	}
	if _, err := w.s.UpdateProject(w.carolCx, redManual.ID, ptr("Taken"), nil); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Red project rename from Blue = %v", err)
	}
	if _, err := w.s.ProjectEvents(w.carolCx, redManual.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Red project events from Blue = %v", err)
	}
	dests, err := w.s.DestinationWorkspaces(w.carolCx)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range dests {
		if d.ConnectionID != w.desktopConn {
			t.Fatalf("destination on a connection Carol cannot use: %+v", d)
		}
	}
	if _, _, err := w.s.WorkspaceCatalog(w.carolCx, w.laptopConn); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Alice's catalog for Carol = %v", err)
	}
	if _, _, err := w.s.WorkspaceCatalog(w.carolCx, w.redConn); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Red catalog from Blue = %v", err)
	}

	// Once Alice's laptop is usable the private group and its member show.
	w.usable(w.desktopConn, w.laptopConn)
	groups, err = w.s.ListProjectGroups(w.carolCx, "")
	if err != nil {
		t.Fatal(err)
	}
	byID = groupIDs(groups)
	if len(byID[desk["clone"]].Members) != 2 {
		t.Fatalf("shared group with both machines = %+v", byID[desk["clone"]])
	}
	if _, ok := byID[shared["private"]]; !ok {
		t.Fatal("usable discovered group hidden")
	}
	// A project with team work stays visible even when no member is usable.
	if _, err := w.s.CreateTask(w.aliceCtx, db.NewTask{ProjectID: shared["private"], Title: "use it", Prompt: "p"}); err != nil {
		t.Fatal(err)
	}
	w.usable(w.desktopConn)
	if _, err := w.s.GetProjectGroup(w.carolCx, shared["private"]); err != nil {
		t.Fatalf("referenced group = %v", err)
	}
	// Bob in Red never sees Blue projects or destinations.
	w.usable(w.redConn)
	projects, err := w.s.ListProjects(w.redCtx, "all")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range projects {
		if projectTeam(t, w.e, p.ID) != w.red {
			t.Fatalf("Blue project %d listed in Red", p.ID)
		}
		for _, b := range p.Bindings {
			if b.ConnectionID != w.redConn {
				t.Fatalf("binding on another team's connection: %+v", b)
			}
		}
	}
	// The scoped destination lookup for direct starts (#898).
	w.usable(w.desktopConn)
	selector := db.WorkspaceID(w.desktopConn, "clone", "/home/carol/shared")
	if _, err := w.s.ResolveTeamDestination(w.carolCx, w.desktopConn, selector, nil); err != nil {
		t.Fatalf("usable destination = %v", err)
	}
	if _, err := w.s.ResolveTeamDestination(w.carolCx, w.desktopConn, selector, ptr(desk["clone"])); err != nil {
		t.Fatalf("destination in its project = %v", err)
	}
	var outside *db.ConflictError
	if _, err := w.s.ResolveTeamDestination(w.carolCx, w.desktopConn, selector, &manual.ID); !errors.As(err, &outside) || outside.Code != "destination_outside_project" {
		t.Fatalf("destination outside project = %v", err)
	}
	laptopSel := db.WorkspaceID(w.laptopConn, "shared", "/src/shared")
	if _, err := w.s.ResolveTeamDestination(w.carolCx, w.laptopConn, laptopSel, nil); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("unusable destination = %v", err)
	}
	redSel := db.WorkspaceID(w.redConn, "shared", "/src/shared")
	if _, err := w.s.ResolveTeamDestination(w.carolCx, w.redConn, redSel, nil); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Red destination from Blue = %v", err)
	}
	if _, err := w.s.ResolveTeamDestination(t.Context(), w.desktopConn, selector, nil); !errors.Is(err, db.ErrNoTeamScope) {
		t.Fatalf("unscoped destination lookup = %v", err)
	}
	// Legacy reads (no viewer) are unchanged: everything is listed.
	all, err := w.s.ListProjectGroups(ctx, "all")
	if err != nil {
		t.Fatal(err)
	}
	if byAll := groupIDs(all); len(byAll[desk["clone"]].Members) != 2 || byAll[red["shared"]].ID == 0 {
		t.Fatalf("legacy groups = %v", byAll)
	}
}

// Group edits bind the team and reauthorize on confirmation: a stale
// preview needs renewed consent, and revoked access yields no fresh preview.
func caseTeamCatalogGroupEdits(t *testing.T, open Factory) {
	w := newTeamCatalog(t, open)
	ctx := t.Context()
	laptop := refreshGroupWorkspaces(t, w.s, ctx, w.laptopConn, identityWorkspace("app", "/src/app", nil))
	refreshGroupWorkspaces(t, w.s, ctx, w.redConn, identityWorkspace("app", "/src/app", nil))
	target, err := w.s.InsertProject(w.blueCtx, db.Project{Title: "Target"})
	if err != nil {
		t.Fatal(err)
	}
	redTarget, err := w.s.InsertProject(w.redCtx, db.Project{Title: "Red target"})
	if err != nil {
		t.Fatal(err)
	}
	in := db.GroupEditInput{ConnectionID: w.laptopConn, WorkspaceID: db.WorkspaceID(w.laptopConn, "app", "/src/app"), TargetProjectID: &target.ID}

	w.usable(w.desktopConn)
	if _, err := w.s.EditProjectGroup(w.carolCx, in); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("preview of an unusable row = %v", err)
	}
	foreign := in
	foreign.TargetProjectID = &redTarget.ID
	w.usable(w.laptopConn)
	if _, err := w.s.EditProjectGroup(w.aliceCtx, foreign); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("preview into a Red project = %v", err)
	}
	redRow := db.GroupEditInput{ConnectionID: w.redConn, WorkspaceID: db.WorkspaceID(w.redConn, "app", "/src/app"), TargetProjectID: &target.ID}
	if _, err := w.s.EditProjectGroup(w.aliceCtx, redRow); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("preview of a Red row from Blue = %v", err)
	}

	preview, err := w.s.EditProjectGroup(w.aliceCtx, in)
	if err != nil {
		t.Fatal(err)
	}
	// The same preview in another team's scope is another token.
	other, err := w.s.EditProjectGroup(db.WithConnectionUse(as(w.blue, w.owner), func(context.Context, db.ResourceTx) (db.Usable, error) {
		return db.UsableConnections(w.laptopConn), nil
	}), in)
	if err != nil || other.PreviewToken == preview.PreviewToken {
		t.Fatalf("preview token ignores the actor: %v", err)
	}
	// Stale: another member regroups first; renewed consent is required.
	sep := in
	sep.TargetProjectID = nil
	sepPreview, err := w.s.EditProjectGroup(w.aliceCtx, sep)
	if err != nil {
		t.Fatal(err)
	}
	sep.PreviewToken = sepPreview.PreviewToken
	if _, err := w.s.EditProjectGroup(w.aliceCtx, sep); err != nil {
		t.Fatal(err)
	}
	in.PreviewToken = preview.PreviewToken
	var changed *db.PreviewChangedError
	if _, err := w.s.EditProjectGroup(w.aliceCtx, in); !errors.As(err, &changed) {
		t.Fatalf("stale confirmation = %v", err)
	}
	fresh, ok := changed.Fresh.(db.GroupEdit)
	if !ok || fresh.PreviewToken == "" {
		t.Fatalf("stale confirmation fresh preview = %+v", changed.Fresh)
	}
	// Revoked between preview and confirmation: absent, no fresh preview.
	in.PreviewToken = fresh.PreviewToken
	w.usable(w.desktopConn)
	if _, err := w.s.EditProjectGroup(w.aliceCtx, in); !errors.Is(err, db.ErrNotFound) || errors.As(err, &changed) {
		t.Fatalf("confirmation after revocation = %v", err)
	}
	// With access again, the renewed preview applies; a separated row's new
	// group belongs to the row's team.
	w.usable(w.laptopConn)
	applied, err := w.s.EditProjectGroup(w.aliceCtx, in)
	if err != nil || !applied.Applied || applied.Target.ID != target.ID {
		t.Fatalf("renewed confirmation = %+v, %v", applied, err)
	}
	if projectTeam(t, w.e, sepPreview.Source.ID) != w.blue || laptop["app"] == 0 {
		t.Fatal("group outside Blue")
	}
}

// Snippets are the team's, global and project snippets alike. A legacy
// mirror's write-through to its global snippet is checked on the upgrade
// path (TestTeamsUpgrade*): only migrations 0085 and 0088 create mirrors.
func caseTeamCatalogSnippets(t *testing.T, open Factory) {
	w := newTeamCatalog(t, open)
	if _, err := w.s.CreateSnippet(w.blueCtx, db.SnippetPatch{Name: some("Review"), Body: some("Review it")}); err != nil {
		t.Fatal(err)
	}
	redProject, err := w.s.InsertProject(w.redCtx, db.Project{Title: "Red"})
	if err != nil {
		t.Fatal(err)
	}
	blueList, err := w.s.ListSnippets(w.blueCtx)
	if err != nil || len(blueList) != 1 || blueList[0].Name != "Review" {
		t.Fatalf("Blue snippets = %+v, %v", blueList, err)
	}
	review := blueList[0]
	// Red has its own namespace: the same name is fine, the IDs are scoped.
	redSnip, err := w.s.CreateSnippet(w.redCtx, db.SnippetPatch{Name: some("Review"), Body: some("Red review"), ProjectID: some(redProject.ID)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.GetSnippet(w.blueCtx, redSnip.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Red snippet from Blue = %v", err)
	}
	if _, err := w.s.UpdateSnippet(w.blueCtx, redSnip.ID, db.SnippetPatch{Body: some("x")}); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Red snippet edit from Blue = %v", err)
	}
	if err := w.s.DeleteSnippet(w.blueCtx, redSnip.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("Red snippet delete from Blue = %v", err)
	}
	if _, err := w.s.CreateSnippet(w.blueCtx, db.SnippetPatch{Name: some("Review"), Body: some("dup")}); !isConflict(err) {
		t.Fatalf("duplicate team name = %v", err)
	}
	if _, err := w.s.CreateSnippet(w.blueCtx, db.SnippetPatch{Name: some("Cross"), Body: some("x"), ProjectID: some(redProject.ID)}); !isInvalid(err) {
		t.Fatalf("Blue snippet on a Red project = %v", err)
	}
	redList, err := w.s.ListSnippets(w.redCtx)
	if err != nil || len(redList) != 1 || redList[0].Body != "Red review" {
		t.Fatalf("Red snippets = %+v, %v", redList, err)
	}
	if _, err := w.s.UpdateSnippet(w.blueCtx, review.ID, db.SnippetPatch{Body: some("Review carefully")}); err != nil {
		t.Fatal(err)
	}
	if err := w.s.DeleteSnippet(w.blueCtx, review.ID); err != nil {
		t.Fatal(err)
	}
	if after, err := w.s.ListSnippets(w.blueCtx); err != nil || len(after) != 0 {
		t.Fatalf("Blue snippets after delete: %+v, %v", after, err)
	}
}

// A team's default connection is returned only when the caller may use it
// now; writes check the team and use; the default team's reaches the legacy
// preference; a replacement carries it.
func caseTeamCatalogDefaultConnection(t *testing.T, open Factory) {
	w := newTeamCatalog(t, open)
	ctx := t.Context()
	w.usable(w.laptopConn, w.desktopConn)
	if _, err := w.s.SetDefaultConnection(w.aliceCtx, &w.redConn); !isInvalid(err) {
		t.Fatalf("Red connection as Blue default = %v", err)
	}
	p, err := w.s.SetDefaultConnection(w.aliceCtx, &w.laptopConn)
	if err != nil || p.DefaultConnectionID == nil || *p.DefaultConnectionID != w.laptopConn {
		t.Fatalf("Blue default = %+v, %v", p, err)
	}
	legacy, err := w.s.GetPreferences(ctx)
	if err != nil || legacy.DefaultConnectionID == nil || *legacy.DefaultConnectionID != w.laptopConn {
		t.Fatalf("legacy default after default-team write = %+v, %v", legacy, err)
	}
	// A member who cannot use it reads no default.
	w.usable(w.desktopConn)
	if p, err := w.s.GetPreferences(w.carolCx); err != nil || p.DefaultConnectionID != nil {
		t.Fatalf("inaccessible default = %+v, %v", p, err)
	}
	if _, err := w.s.SetDefaultConnection(w.carolCx, &w.laptopConn); !isInvalid(err) {
		t.Fatalf("unusable default write = %v", err)
	}
	// Red's default is its own and never touches the legacy preference.
	w.usable(w.redConn)
	if p, err := w.s.GetPreferences(w.redCtx); err != nil || p.DefaultConnectionID != nil {
		t.Fatalf("Red default before set = %+v, %v", p, err)
	}
	if _, err := w.s.SetDefaultConnection(w.redCtx, &w.redConn); err != nil {
		t.Fatal(err)
	}
	if legacy, err := w.s.GetPreferences(ctx); err != nil || *legacy.DefaultConnectionID != w.laptopConn {
		t.Fatalf("legacy default after Red write = %+v, %v", legacy, err)
	}
	// A replacement on the same registration carries the team default.
	sw, err := w.s.SwitchInstance(ctx, w.redBox, harness.Descriptor{Kind: "t3"}, "groups-t3-next", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	w.usable(sw.New)
	if p, err := w.s.GetPreferences(w.redCtx); err != nil || p.DefaultConnectionID == nil || *p.DefaultConnectionID != sw.New {
		t.Fatalf("Red default after replacement = %+v, %v (switch %+v)", p, err, sw)
	}
	if _, err := w.s.SetDefaultConnection(w.redCtx, nil); err != nil {
		t.Fatal(err)
	}
	if p, err := w.s.GetPreferences(w.redCtx); err != nil || p.DefaultConnectionID != nil {
		t.Fatalf("cleared Red default = %+v, %v", p, err)
	}
}
