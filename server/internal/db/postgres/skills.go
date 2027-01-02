//go:build postgres

package postgres

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type skills struct{ *runner }

func (t *tx) Skills() store.SkillRows { return skills{t.r} }

func (r skills) List(ctx context.Context, user int64) ([]store.Skill, error) {
	rows, err := r.Query(ctx, `SELECT id, name, description, repository, folder, branch, commit_sha, hash, files, size, updated_at
FROM skills WHERE user_id = $1 ORDER BY name`, user)
	if err != nil {
		return nil, err
	}
	out, err := collectRows(rows, func(row rowScanner) (store.Skill, error) {
		s := store.Skill{Machines: []store.SkillMachine{}}
		return s, row.Scan(&s.ID, &s.Name, &s.Description, &s.Repository, &s.Folder, &s.Branch, &s.Commit, &s.Hash, &s.Files, &s.Size, &s.UpdatedAt)
	})
	if err != nil {
		return nil, err
	}
	at := map[int64]int{}
	for i, s := range out {
		at[s.ID] = i
	}
	rows, err = r.Query(ctx, `SELECT u.skill_id, m.id, m.label FROM machine_skills u
JOIN skills s ON s.id = u.skill_id JOIN machines m ON m.id = u.machine_id
WHERE s.user_id = $1 AND m.removed_at IS NULL ORDER BY m.id`, user)
	if err != nil {
		return nil, err
	}
	_, err = collectRows(rows, func(row rowScanner) (m store.SkillMachine, err error) {
		var id int64
		if err := row.Scan(&id, &m.ID, &m.Label); err != nil {
			return m, err
		}
		if i, ok := at[id]; ok {
			out[i].Machines = append(out[i].Machines, m)
		}
		return m, nil
	})
	return out, err
}

func (r skills) Insert(ctx context.Context, user int64, s store.Skill, pack []byte) (bool, error) {
	res, err := r.Exec(ctx, `INSERT INTO skills(user_id, name, description, repository, folder, branch, commit_sha, hash, files, size, updated_at, pack)
VALUES($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, `+nowSQL+`, $11) ON CONFLICT(user_id, name) DO NOTHING`,
		user, s.Name, s.Description, s.Repository, s.Folder, s.Branch, s.Commit, s.Hash, s.Files, s.Size, pack)
	return err == nil && res.RowsAffected() == 1, err
}

func (r skills) Update(ctx context.Context, user int64, s store.Skill, from string, pack []byte) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE skills SET description = $4, commit_sha = $5, hash = $6, files = $7, size = $8, pack = $9, updated_at = `+nowSQL+`
WHERE user_id = $1 AND id = $2 AND commit_sha = $3`, user, s.ID, from, s.Description, s.Commit, s.Hash, s.Files, s.Size, pack)
	return err == nil && res.RowsAffected() == 1, err
}

func (r skills) Delete(ctx context.Context, user, id int64) (bool, error) {
	res, err := r.Exec(ctx, `DELETE FROM skills WHERE user_id = $1 AND id = $2`, user, id)
	return err == nil && res.RowsAffected() == 1, err
}

func (r skills) Pack(ctx context.Context, user, id int64) ([]byte, error) {
	var pack []byte
	err := notFound(r.QueryRow(ctx, `SELECT pack FROM skills WHERE user_id = $1 AND id = $2`, user, id).Scan(&pack))
	return pack, err
}

func (r skills) Part(ctx context.Context, machine int64, hash string, offset, n int64) (data []byte, size int64, err error) {
	err = notFound(r.QueryRow(ctx, `SELECT substr(s.pack, $3, $4), length(s.pack) FROM machine_skills u JOIN skills s ON s.id = u.skill_id
WHERE u.machine_id = $1 AND s.hash = $2 LIMIT 1`, machine, hash, offset+1, n).Scan(&data, &size))
	return data, size, err
}

func (r skills) Machines(ctx context.Context, machine int64) ([]store.MachineSkills, error) {
	rows, err := r.Query(ctx, `SELECT m.id, m.label, COALESCE(r.owner_user_id, 1)
FROM machines m LEFT JOIN machine_registrations r ON r.machine_id = m.id
WHERE m.removed_at IS NULL AND ($1 = 0 OR m.id = $1) ORDER BY m.id`, machine)
	if err != nil {
		return nil, err
	}
	out, err := collectRows(rows, func(row rowScanner) (store.MachineSkills, error) {
		m := store.MachineSkills{Skills: []store.MachineSkill{}}
		return m, row.Scan(&m.MachineID, &m.Label, &m.OwnerUserID)
	})
	if err != nil {
		return nil, err
	}
	at := map[int64]int{}
	for i, m := range out {
		at[m.MachineID] = i
	}
	rows, err = r.Query(ctx, `SELECT u.machine_id, s.id, s.name, s.hash, u.id FROM machine_skills u JOIN skills s ON s.id = u.skill_id
WHERE $1 = 0 OR u.machine_id = $1 ORDER BY s.name`, machine)
	if err != nil {
		return nil, err
	}
	_, err = collectRows(rows, func(row rowScanner) (s store.MachineSkill, err error) {
		var id int64
		if err := row.Scan(&id, &s.ID, &s.Name, &s.Hash, &s.Added); err != nil {
			return s, err
		}
		if i, ok := at[id]; ok {
			out[i].Skills = append(out[i].Skills, s)
		}
		return s, nil
	})
	return out, err
}

func (r skills) AddToMachine(ctx context.Context, machine, skill int64) error {
	if err := r.RemoveFromMachine(ctx, machine, skill); err != nil {
		return err
	}
	_, err := r.Exec(ctx, `INSERT INTO machine_skills(machine_id, skill_id) VALUES($1, $2)`, machine, skill)
	return err
}

func (r skills) RemoveFromMachine(ctx context.Context, machine, skill int64) error {
	_, err := r.Exec(ctx, `DELETE FROM machine_skills WHERE machine_id = $1 AND skill_id = $2`, machine, skill)
	return err
}

func (r skills) ForgetMachine(ctx context.Context, machine int64) error {
	_, err := r.Exec(ctx, `DELETE FROM machine_skills WHERE machine_id = $1`, machine)
	return err
}
