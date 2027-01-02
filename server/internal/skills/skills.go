// Package skills keeps each person's library of shared skills from public
// GitHub repositories and brings them to the machines they chose
// (docs/adr/0052-shared-instructions.md). Every skill is pinned to a commit and
// Stage has its files, so a machine never asks GitHub. Nothing of a skill is
// ever run here.
package skills

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/flexdinesh/stage/server/internal/agentfiles"
	"github.com/flexdinesh/stage/server/internal/db"
	"github.com/flexdinesh/stage/server/internal/delivery"
	"github.com/flexdinesh/stage/server/internal/skillpack"
	"github.com/flexdinesh/stage/server/internal/workerchan"
)

const (
	// CodeNotAddable: the folder has no skill Stage takes.
	CodeNotAddable = "skill_not_addable"
	// CodeNotOnMachine: the action needs the skill on the machine.
	CodeNotOnMachine = "skill_not_on_machine"

	// maxAdd and maxAddBytes bound one Add.
	maxAdd      = 100
	maxAddBytes = 50 << 20
	// maxLibrary is the most skills one person keeps.
	maxLibrary = 200

	// callTimeout bounds one delivery: a slow line may get large skills.
	callTimeout = 5 * time.Minute
	// answerTimeout is how long a person waits for it.
	answerTimeout = 15 * time.Second
)

// Service is the libraries and their delivery.
type Service struct {
	store *db.Store
	hub   delivery.Hub
	local *agentfiles.Skills
	git   *gitHub
	log   *slog.Logger
	lanes delivery.Lanes
	last  delivery.Last[agentfiles.SkillFolder]
}

// New is the service. local is the main server's own machine (nil: it keeps no
// skills), and github sends the requests to GitHub (nil: the network).
func New(store *db.Store, hub delivery.Hub, local *agentfiles.Skills, github http.RoundTripper, log *slog.Logger) *Service {
	s := &Service{store: store, hub: hub, local: local, git: newGitHub(github), log: log}
	hub.OnReady(func(id int64) { go s.reconcile(context.Background(), id) })
	return s
}

// Listing is the skills of a repository at one commit.
type Listing struct {
	Repository string `json:"repository"`
	// Branch is the branch, tag or commit that was asked for.
	Branch string  `json:"branch"`
	Commit string  `json:"commit"`
	Skills []Found `json:"skills"`
}

// Find lists the skills of a public repository.
func (s *Service) Find(ctx context.Context, where, ref, folder string) (Listing, error) {
	src, err := parseSource(where, ref, folder)
	if err != nil {
		return Listing{}, err
	}
	var out Listing
	out.Repository, out.Branch, folder, out.Commit, err = s.git.resolve(ctx, src)
	if err != nil {
		return Listing{}, err
	}
	a, err := s.git.archive(ctx, out.Repository, out.Commit)
	if err != nil {
		return Listing{}, err
	}
	defer a.Close()
	out.Skills = a.skills(folder)
	return out, nil
}

// Choice is skills of one repository to add.
type Choice struct {
	Repository string   `json:"repository"`
	Branch     string   `json:"branch"`
	Commit     string   `json:"commit"`
	Folders    []string `json:"folders"`
}

// Add adds the chosen folders at that exact commit to user's library, all or
// none, and returns the library.
func (s *Service) Add(ctx context.Context, user int64, c Choice) ([]db.Skill, error) {
	folders := slices.Compact(slices.Sorted(slices.Values(c.Folders)))
	err := errors.Join(checkRepo(c.Repository), checkRef(c.Branch))
	for _, f := range folders {
		err = errors.Join(err, checkFolder(f))
	}
	switch {
	case err != nil:
		return nil, err
	case !commitSHA.MatchString(c.Commit):
		return nil, db.Invalid("commit: the full commit the skills were found at")
	case len(folders) == 0 || len(folders) > maxAdd:
		return nil, db.Invalid("folders: 1 to %d", maxAdd)
	}
	have, err := s.store.ListSkills(ctx, user)
	if err != nil {
		return nil, err
	}
	if len(have)+len(folders) > maxLibrary {
		return nil, db.Invalid("You can keep at most %d shared skills.", maxLibrary)
	}
	a, err := s.git.archive(ctx, c.Repository, c.Commit)
	if err != nil {
		return nil, err
	}
	defer a.Close()
	size := int64(0)
	for _, folder := range folders {
		f, err := addable(a, c.Repository, folder)
		if err != nil {
			return nil, err
		}
		if size += f.Size; size > maxAddBytes {
			return nil, db.Invalid("These skills are larger than %d MB together. Add fewer at once.", maxAddBytes>>20)
		}
	}
	files, err := a.load(ctx, folders)
	if err != nil {
		return nil, err
	}
	add := make([]db.NewSkill, 0, len(folders))
	for _, folder := range folders {
		n, err := packed(a.skill(folder), files[folder])
		if err != nil {
			return nil, err
		}
		n.Repository, n.Branch, n.Commit = c.Repository, c.Branch, c.Commit
		add = append(add, n)
	}
	return s.store.AddSkills(ctx, user, add)
}

// addable is the skill in folder, when Stage takes it.
func addable(a *archive, repo, folder string) (*Found, error) {
	f := a.skill(folder)
	switch {
	case f == nil:
		return nil, &db.ConflictError{Code: CodeNotAddable, Msg: fmt.Sprintf("%s has no valid skill in %q.", at(repo, a.commit), folder)}
	case f.Problem != "":
		return nil, &db.ConflictError{Code: CodeNotAddable, Msg: fmt.Sprintf("Stage can't add %s: %s.", f.Name, f.Problem)}
	}
	return f, nil
}

func packed(f *Found, files []skillpack.File) (db.NewSkill, error) {
	pack, err := skillpack.Pack(files)
	return db.NewSkill{Pack: pack, Skill: db.Skill{Name: f.Name, Description: f.Description, Folder: f.Folder,
		Hash: skillpack.ManifestOf(files).Hash(), Files: f.Files, Size: f.Size}}, err
}

// Update is what Check found for one skill.
type Update struct {
	ID int64 `json:"id"`
	// Commit has other files for it ("": it is up to date).
	Commit string `json:"commit,omitempty"`
	// Problem says why it can't be checked or updated.
	Problem string `json:"problem,omitempty"`
}

// Check looks at the branch of each of user's skills. One whose folder differs
// there has an update to review.
func (s *Service) Check(ctx context.Context, user int64) ([]Update, error) {
	all, err := s.store.ListSkills(ctx, user)
	if err != nil {
		return nil, err
	}
	out := make([]Update, len(all))
	type branch struct{ repo, name string }
	groups := map[branch][]int{}
	order := []branch{}
	for i, sk := range all {
		out[i].ID = sk.ID
		b := branch{sk.Repository, sk.Branch}
		if groups[b] == nil {
			order = append(order, b)
		}
		groups[b] = append(groups[b], i)
	}
	for _, b := range order {
		err := s.check(ctx, b.repo, b.name, groups[b], all, out)
		var limited *db.RateLimitedError
		if errors.As(err, &limited) || ctx.Err() != nil {
			return nil, err
		}
		for _, i := range groups[b] {
			if err != nil {
				out[i] = Update{ID: all[i].ID, Problem: err.Error()}
			}
		}
	}
	return out, nil
}

func (s *Service) check(ctx context.Context, repo, branch string, group []int, all []db.Skill, out []Update) error {
	commit, err := s.git.commit(ctx, repo, branch)
	if errors.Is(err, errNone) {
		return unavailable("GitHub no longer has %s of %s.", branch, repo)
	}
	if err != nil {
		return err
	}
	group = slices.DeleteFunc(slices.Clone(group), func(i int) bool { return all[i].Commit == commit })
	if len(group) == 0 {
		return nil
	}
	a, err := s.git.archive(ctx, repo, commit)
	if err != nil {
		return err
	}
	defer a.Close()
	for _, i := range group {
		files, err := next(ctx, a, all[i])
		switch {
		case err != nil:
			out[i].Problem = err.Error()
		case skillpack.ManifestOf(files).Hash() != all[i].Hash:
			out[i].Commit = commit
		}
	}
	return nil
}

// next is sk's files in a, when it is still the same skill there.
func next(ctx context.Context, a *archive, sk db.Skill) ([]skillpack.File, error) {
	f, err := addable(a, sk.Repository, sk.Folder)
	if err != nil {
		return nil, err
	}
	if f.Name != sk.Name {
		return nil, &db.ConflictError{Code: CodeNotAddable, Msg: fmt.Sprintf("%s is named %s there. Add it as a new skill.", sk.Name, f.Name)}
	}
	files, err := a.load(ctx, []string{sk.Folder})
	return files[sk.Folder], err
}

// Review is what an update changes.
type Review struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// From is the commit in the library, and To the one reviewed.
	From    string   `json:"from"`
	To      string   `json:"to"`
	Changes []Change `json:"changes"`
}

// Review compares user's skill with the one at commit.
func (s *Service) Review(ctx context.Context, user, id int64, commit string) (Review, error) {
	sk, files, err := s.at(ctx, user, id, commit)
	if err != nil {
		return Review{}, err
	}
	pack, err := s.store.SkillPack(ctx, user, id)
	if err != nil {
		return Review{}, err
	}
	old, err := skillpack.Unpack(pack)
	if err != nil {
		return Review{}, err
	}
	// The library may have moved on meanwhile: From names what was compared.
	if skillpack.ManifestOf(old).Hash() != sk.Hash {
		return Review{}, changed()
	}
	return Review{ID: sk.ID, Name: sk.Name, From: sk.Commit, To: commit, Changes: changes(old, files)}, nil
}

func changed() error {
	return &db.ConflictError{Code: db.CodeSkillChanged, Msg: "This skill changed since you reviewed the update. Check for updates and review it again."}
}

// at is user's skill, and its files at commit.
func (s *Service) at(ctx context.Context, user, id int64, commit string) (db.Skill, []skillpack.File, error) {
	if !commitSHA.MatchString(commit) {
		return db.Skill{}, nil, db.Invalid("commit: the full commit Check found")
	}
	sk, err := s.store.GetSkill(ctx, user, id)
	if err != nil {
		return sk, nil, err
	}
	a, err := s.git.archive(ctx, sk.Repository, commit)
	if err != nil {
		return sk, nil, err
	}
	defer a.Close()
	files, err := next(ctx, a, sk)
	return sk, files, err
}

// Apply makes user's skill, still at from, what it was at the commit they
// reviewed, and brings it to its machines.
func (s *Service) Apply(ctx context.Context, user, id int64, from, commit string) (db.Skill, []Machine, error) {
	sk, files, err := s.at(ctx, user, id, commit)
	if err != nil {
		return sk, nil, err
	}
	if sk.Commit != from {
		return sk, nil, changed()
	}
	main := slices.IndexFunc(files, func(f skillpack.File) bool { return f.Path == skillpack.MainFile })
	m, err := readMeta(files[main].Data)
	if err != nil {
		return sk, nil, err
	}
	size := int64(0)
	for _, f := range files {
		size += int64(len(f.Data))
	}
	n, err := packed(&Found{Name: m.Name, Description: m.Description, Folder: sk.Folder, Files: len(files), Size: size}, files)
	if err != nil {
		return sk, nil, err
	}
	n.ID, n.Commit = sk.ID, commit
	if sk, err = s.store.UpdateSkill(ctx, user, n, from); err != nil {
		return sk, nil, err
	}
	return sk, s.deliverAll(ctx, sk.Machines), nil
}

// Delete removes user's skill from the library and from its machines.
func (s *Service) Delete(ctx context.Context, user, id int64) ([]Machine, error) {
	sk, err := s.store.DeleteSkill(ctx, user, id)
	if err != nil {
		return nil, err
	}
	return s.deliverAll(ctx, sk.Machines), nil
}

// Machine is the shared skills of one machine.
type Machine struct {
	MachineID int64  `json:"machineId"`
	Label     string `json:"label"`
	// Skills are the ones its owner added.
	Skills []MachineSkill `json:"skills"`
	Status string         `json:"status"`
	// Reason says why Status is failed, unless a folder says it.
	Reason string `json:"reason,omitempty"`
	// Folders is what the machine last answered while it is offline, and empty
	// when it has not since this server started.
	Folders []agentfiles.SkillFolder `json:"folders"`
}

// MachineSkill names a skill on a machine.
type MachineSkill struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// Machine is what user's machine uses. Only its owner sees it.
func (s *Service) Machine(ctx context.Context, user, machine int64) (Machine, error) {
	m, err := s.owned(ctx, user, machine)
	if err != nil {
		return Machine{}, err
	}
	out, _ := s.known(m)
	return out, nil
}

// SetMachine adds one of user's skills to their machine, again when it is
// there, or removes it, and brings that there.
func (s *Service) SetMachine(ctx context.Context, user, machine, skill int64, on bool) (Machine, error) {
	if err := s.store.SetMachineSkill(ctx, user, machine, skill, on); err != nil {
		return Machine{}, err
	}
	return s.wait(ctx, machine, s.deliver)
}

// Use puts the shared skill in the folder agent reads it from, in place of the
// person's own, edited or deleted one, which Stage keeps.
func (s *Service) Use(ctx context.Context, user, machine, skill int64, agent string) (Machine, error) {
	m, err := s.owned(ctx, user, machine)
	if err != nil {
		return Machine{}, err
	}
	i := slices.IndexFunc(m.Skills, func(sk db.MachineSkill) bool { return sk.ID == skill })
	if i < 0 {
		return Machine{}, &db.ConflictError{Code: CodeNotOnMachine, Msg: "Add the skill to this machine first."}
	}
	name := m.Skills[i].Name
	return s.wait(ctx, machine, func(ctx context.Context, machine int64) (Machine, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
		defer cancel()
		defer s.lanes.Lock(machine)()
		m, err := s.store.GetMachineSkills(ctx, machine) // as it is now
		if err != nil {
			return Machine{}, err
		}
		st, err := s.send(ctx, m, agentfiles.UseSkill{Name: name, Agent: agent})
		if err != nil {
			return Machine{}, err
		}
		return s.answered(m, st), nil
	})
}

// Watch looks at every machine again each interval until ctx ends. It never
// asks GitHub.
func (s *Service) Watch(ctx context.Context, every time.Duration) {
	delivery.Watch(ctx, every, func(ctx context.Context) []int64 {
		ms, err := s.store.ListMachineSkills(ctx)
		if err != nil && ctx.Err() == nil {
			s.log.Warn("shared skills", "err", err)
		}
		ids := make([]int64, len(ms))
		for i, m := range ms {
			ids[i] = m.MachineID
		}
		return ids
	}, s.reconcile)
}

func (s *Service) reconcile(ctx context.Context, machine int64) {
	if _, err := s.deliver(ctx, machine); err != nil && ctx.Err() == nil && !errors.Is(err, db.ErrNotFound) {
		s.log.Warn("shared skills", "machine", machine, "err", err)
	}
}

func (s *Service) deliverAll(ctx context.Context, machines []db.SkillMachine) []Machine {
	out := make([]Machine, len(machines))
	var wg sync.WaitGroup
	for i, m := range machines {
		wg.Go(func() {
			var err error
			if out[i], err = s.wait(ctx, m.ID, s.deliver); err != nil {
				out[i] = Machine{MachineID: m.ID, Label: m.Label, Skills: []MachineSkill{}, Folders: []agentfiles.SkillFolder{}, Status: delivery.StatusFailed, Reason: err.Error()}
			}
		})
	}
	wg.Wait()
	return out
}

// wait runs a delivery to machine and answers after answerTimeout at the latest:
// what takes longer goes on without the person.
func (s *Service) wait(ctx context.Context, machine int64, run func(context.Context, int64) (Machine, error)) (Machine, error) {
	type answer struct {
		m   Machine
		err error
	}
	done := make(chan answer, 1)
	go func() {
		m, err := run(ctx, machine)
		done <- answer{m, err}
	}()
	t := time.NewTimer(answerTimeout)
	defer t.Stop()
	select {
	case a := <-done:
		return a.m, a.err
	case <-t.C:
	}
	m, err := s.store.GetMachineSkills(ctx, machine)
	if err != nil {
		return Machine{}, err
	}
	out, _ := s.known(m)
	return out, nil
}

// deliver brings machine to what its owner wants now. It outlives the request
// that asked for it: the change is saved already.
func (s *Service) deliver(ctx context.Context, machine int64) (Machine, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), callTimeout)
	defer cancel()
	defer s.lanes.Lock(machine)()
	m, err := s.store.GetMachineSkills(ctx, machine)
	if err != nil {
		return Machine{}, err
	}
	// The local look is cheap and puts right what changed on disk. A worker
	// does that itself, and only needs a state it does not have.
	if out, settled := s.known(m); settled && machine != db.LocalMachine {
		return out, nil
	}
	st, err := s.send(ctx, m, agentfiles.UseSkill{})
	if err == nil {
		return s.answered(m, st), nil
	}
	status, reason, ok := delivery.Missed(err)
	if !ok {
		return Machine{}, err
	}
	return s.without(m, status, reason), nil
}

// send applies m's skills there and returns what its folders are then. The
// machine asks for the files it does not have.
func (s *Service) send(ctx context.Context, m db.MachineSkills, use agentfiles.UseSkill) (*agentfiles.SkillsState, error) {
	part := func(ctx context.Context, hash string, offset, n int64) ([]byte, int64, error) {
		return s.store.SkillPart(ctx, m.MachineID, hash, offset, n)
	}
	if m.MachineID == db.LocalMachine {
		if s.local == nil {
			return nil, delivery.ErrNoFiles
		}
		st, err := s.local.Apply(ctx, wanted(m), use, func(ctx context.Context, hash string) ([]byte, error) {
			data, _, err := part(ctx, hash, 0, 2*skillpack.MaxBytes)
			return data, err
		})
		if err != nil {
			return nil, &workerchan.RemoteError{Code: workerchan.CodeAgentNotFound, Message: err.Error()}
		}
		return st, nil
	}
	req := workerchan.SkillsRequest{Skills: wanted(m)}
	if use.Name != "" {
		req.Use = &use
	}
	raw, err := s.hub.CallRequiringKindWith(ctx, m.MachineID, workerchan.KindWorkerAgentFiles, workerchan.KindWorkerAgentFilesSkills,
		workerchan.AgentFilesRequest{Skills: &req}, callTimeout, func(ctx context.Context, env workerchan.Envelope) (any, error) {
			var ask workerchan.SkillPartRequest
			if env.Kind != workerchan.KindAgentSkill {
				return nil, &workerchan.RemoteError{Code: workerchan.CodeUnknownKind, Message: "not part of this request: " + env.Kind}
			}
			if err := json.Unmarshal(env.Body, &ask); err != nil {
				return nil, err
			}
			data, size, err := part(ctx, ask.Hash, ask.Offset, workerchan.SkillPartBytes)
			return workerchan.SkillPart{Data: data, Size: size}, err
		})
	if err != nil {
		return nil, err
	}
	var out workerchan.AgentFiles
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	if out.Skills == nil {
		return nil, &workerchan.RemoteError{Code: workerchan.CodeInternal, Message: "The worker did not say what it did."}
	}
	return out.Skills, nil
}

// known is m as its machine last reported it. settled is false while asking the
// machine could change that.
func (s *Service) known(m db.MachineSkills) (out Machine, settled bool) {
	st := s.local.State()
	if m.MachineID != db.LocalMachine {
		files, status := delivery.Reported(s.hub, m.MachineID, workerchan.KindWorkerAgentFilesSkills)
		if status != "" {
			return s.without(m, status, ""), true
		}
		st = files.Skills
	}
	if st == nil || st.Wanted != agentfiles.SkillsDigest(wanted(m)) {
		out = view(m)
		out.Status = delivery.StatusPending
		return out, false
	}
	return s.answered(m, st), !st.Has(agentfiles.StatusWaiting)
}

func (s *Service) owned(ctx context.Context, user, machine int64) (db.MachineSkills, error) {
	m, err := s.store.GetMachineSkills(ctx, machine)
	if err == nil && m.OwnerUserID != user {
		err = db.NotMachineOwner()
	}
	return m, err
}

func wanted(m db.MachineSkills) []agentfiles.WantedSkill {
	out := make([]agentfiles.WantedSkill, len(m.Skills))
	for i, sk := range m.Skills {
		out[i] = agentfiles.WantedSkill{Name: sk.Name, Hash: sk.Hash, Added: sk.Added}
	}
	return out
}

func view(m db.MachineSkills) Machine {
	out := Machine{MachineID: m.MachineID, Label: m.Label, Skills: make([]MachineSkill, len(m.Skills)), Folders: []agentfiles.SkillFolder{}}
	for i, sk := range m.Skills {
		out.Skills[i] = MachineSkill{ID: sk.ID, Name: sk.Name}
	}
	return out
}

// without is m while its machine did not answer, or not now.
func (s *Service) without(m db.MachineSkills, status, reason string) Machine {
	out := view(m)
	out.Status, out.Reason = status, reason
	if status == delivery.StatusOffline {
		out.Folders = s.last.Get(m.MachineID, m.OwnerUserID)
	}
	return out
}

func (s *Service) answered(m db.MachineSkills, st *agentfiles.SkillsState) Machine {
	s.last.Set(m.MachineID, m.OwnerUserID, st.Folders)
	out := view(m)
	out.Folders = st.Folders
	switch {
	case st.Has(agentfiles.StatusFailed):
		out.Status = delivery.StatusFailed
	case st.Has(agentfiles.StatusWaiting):
		out.Status = delivery.StatusPending
	default:
		out.Status = delivery.StatusUpdated
	}
	return out
}
