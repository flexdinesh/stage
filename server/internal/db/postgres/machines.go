//go:build postgres

package postgres

import (
	"context"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type machines struct{ *runner }

func (t *tx) Machines() store.Machines { return machines{t.r} }

func (r machines) Get(ctx context.Context, id int64) (store.Machine, error) {
	var m store.Machine
	err := r.QueryRow(ctx, `SELECT id,label,created_by_user_id FROM machines WHERE id=$1`, id).Scan(&m.ID, &m.Label, &m.CreatedBy)
	return m, notFound(err)
}

const effectiveMachineColor = `COALESCE(NULLIF(color_override, ''), auto_color)`

const effectiveMachineFormFactor = `CASE WHEN icon_override IN ('laptop', 'desktop', 'server') THEN icon_override ELSE form_factor END`

func (r machines) List(ctx context.Context, id int64) ([]store.MachineInfo, error) {
	rows, err := r.Query(ctx, `SELECT id,label,created_by_user_id,created_at,last_seen_at,version,update_policy,update_alert,os,cli,`+effectiveMachineColor+`,color_override,`+effectiveMachineFormFactor+`,distro,icon_override,run_limit,elevated FROM machines WHERE removed_at IS NULL AND ($1::bigint=0 OR id=$1::bigint) ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	ms, err := collectRows(rows, func(r rowScanner) (store.MachineInfo, error) {
		var m store.MachineInfo
		err := r.Scan(&m.ID, &m.Label, &m.CreatedBy, &m.CreatedAt, &m.LastSeenAt, &m.Version, &m.UpdatePolicy, &m.UpdateAlert, &m.OS, &m.CLI, &m.Color, &m.ColorOverride, &m.FormFactor, &m.Distro, &m.IconOverride, &m.RunLimit, &m.Elevated)
		m.Connections = []store.MachineConnection{}
		return m, err
	})
	if err != nil || len(ms) == 0 {
		return ms, err
	}
	rows, err = r.Query(ctx, `SELECT machine_id,id,harness,label FROM harness_connections WHERE active AND ($1::bigint=0 OR machine_id=$1::bigint) ORDER BY id`, id)
	if err != nil {
		return nil, err
	}
	type conn struct {
		machine int64
		c       store.MachineConnection
	}
	cs, err := collectRows(rows, func(r rowScanner) (conn, error) {
		var c conn
		err := r.Scan(&c.machine, &c.c.ID, &c.c.Harness, &c.c.Label)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	for i := range ms {
		for _, c := range cs {
			if c.machine == ms[i].ID {
				ms[i].Connections = append(ms[i].Connections, c.c)
			}
		}
	}
	return ms, nil
}

func (r machines) PrunePairings(ctx context.Context, before time.Time) error {
	_, err := r.Exec(ctx, `DELETE FROM pairing_codes WHERE COALESCE(redeemed_at,expires_at)<$1`, before)
	return err
}

func (r machines) InsertPairing(ctx context.Context, hash []byte, label string, createdBy int64, expiresAt time.Time, target *int64) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `INSERT INTO pairing_codes(secret_hash,label,created_by_user_id,expires_at,target_machine_id) VALUES($1,$2,$3,$4,$5) RETURNING id`,
		hash, label, createdBy, expiresAt, target).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, scopeNew(ctx, r.runner, id, scopeNewPairingCodeSQL)
}

func (r machines) Pairing(ctx context.Context, id int64) (store.PairingRow, error) {
	var p store.PairingRow
	err := r.QueryRow(ctx, `SELECT expires_at,machine_id,expires_at>`+nowSQL+` FROM pairing_codes WHERE id=$1`, id).Scan(&p.ExpiresAt, &p.MachineID, &p.Live)
	return p, notFound(err)
}

func (r machines) DeleteUnredeemedPairing(ctx context.Context, id int64) error {
	_, err := r.Exec(ctx, `DELETE FROM pairing_codes WHERE id=$1 AND redeemed_at IS NULL`, id)
	return err
}

func (r machines) RedeemablePairing(ctx context.Context, id int64) (store.PairingSecret, error) {
	var p store.PairingSecret
	// Serialize redemptions before checking the host identity. Otherwise a
	// loser can see the winner's new registration after reading a live code.
	err := r.QueryRow(ctx, `SELECT secret_hash,label,created_by_user_id,target_machine_id FROM pairing_codes WHERE id=$1 AND redeemed_at IS NULL AND expires_at>`+nowSQL+` FOR NO KEY UPDATE`, id).Scan(&p.Hash, &p.Label, &p.CreatedBy, &p.Target)
	return p, notFound(err)
}

func (r machines) MarkRedeemed(ctx context.Context, id, machine int64) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE pairing_codes SET redeemed_at=`+nowSQL+`,machine_id=$2 WHERE id=$1 AND redeemed_at IS NULL`, id, machine)
	return res.RowsAffected() == 1, err
}

func (r machines) ColorsForUpdate(ctx context.Context, teamID int64) ([]string, error) {
	if err := lockRows(ctx, r.runner, "teams", []int64{teamID}); err != nil {
		return nil, err
	}
	rows, err := r.Query(ctx, `SELECT `+effectiveMachineColor+` FROM machines m
		JOIN machine_registrations r ON r.machine_id = m.id
		WHERE r.team_id = $1 AND m.removed_at IS NULL`, teamID)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, rowTo[string])
}

func (r machines) InsertMachine(ctx context.Context, label string, createdBy int64, version, fingerprint, autoColor string) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `INSERT INTO machines(label,created_by_user_id,last_seen_at,version,fingerprint,auto_color,update_policy) VALUES($1,$2,`+nowSQL+`,$3,$4,$5,'auto') RETURNING id`, label, createdBy, version, fingerprint, autoColor).Scan(&id)
	if err != nil {
		return 0, err
	}
	return id, scopeNew(ctx, r.runner, id, scopeNewMachineSQL, scopeNewMachineGrantSQL)
}

func (r machines) SetLabel(ctx context.Context, id int64, label string) error {
	_, err := r.Exec(ctx, `UPDATE machines SET label=$2 WHERE id=$1`, id, label)
	return err
}

func (r machines) SetLabelIfEmpty(ctx context.Context, id int64, label string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET label=$2 WHERE id=$1 AND label=''`, id, label)
	return res.RowsAffected() > 0, err
}

func (r machines) Rename(ctx context.Context, id int64, label string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET label=$2 WHERE id=$1 AND removed_at IS NULL`, id, label)
	return res.RowsAffected() > 0, err
}

func (r machines) SetColorOverride(ctx context.Context, id int64, color string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET color_override=$2 WHERE id=$1 AND removed_at IS NULL`, id, color)
	return res.RowsAffected() > 0, err
}

func (r machines) SetIconOverride(ctx context.Context, id int64, icon string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET icon_override=$2 WHERE id=$1 AND removed_at IS NULL`, id, icon)
	return res.RowsAffected() > 0, err
}

func (r machines) SetRunLimit(ctx context.Context, id int64, limit *int) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET run_limit=$2 WHERE id=$1 AND removed_at IS NULL`, id, limit)
	return res.RowsAffected() > 0, err
}

func (r machines) SetElevated(ctx context.Context, id int64, policy string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET elevated=$2 WHERE id=$1 AND removed_at IS NULL`, id, policy)
	return res.RowsAffected() > 0, err
}

func (r machines) SetUpdatePolicy(ctx context.Context, id int64, policy string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET update_policy=$2 WHERE id=$1 AND removed_at IS NULL`, id, policy)
	return res.RowsAffected() > 0, err
}

func (r machines) SetUpdateAlert(ctx context.Context, id int64, target string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET update_alert=$2 WHERE id=$1 AND removed_at IS NULL AND update_alert<>$2`, id, target)
	return res.RowsAffected() > 0, err
}

func (r machines) InsertEnrollmentKey(ctx context.Context, hash []byte, label string, createdBy int64, expiresAt *time.Time, maxUses *int64, updatePolicy string) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `INSERT INTO enrollment_keys(secret_hash,label,created_by_user_id,expires_at,max_uses,update_policy) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`,
		hash, label, createdBy, expiresAt, maxUses, updatePolicy).Scan(&id)
	if err != nil {
		return id, err
	}
	return id, scopeNew(ctx, r.runner, id, scopeNewEnrollmentKeySQL)
}

func (r machines) EnrollmentKeys(ctx context.Context, id int64) ([]store.EnrollmentKeyRow, error) {
	rows, err := r.Query(ctx, `SELECT id,label,created_by_user_id,created_at,expires_at,max_uses,uses,update_policy,last_used_at FROM enrollment_keys WHERE ($1::bigint=0 OR id=$1::bigint) ORDER BY id DESC`, id)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(r rowScanner) (store.EnrollmentKeyRow, error) {
		var k store.EnrollmentKeyRow
		err := r.Scan(&k.ID, &k.Label, &k.CreatedBy, &k.CreatedAt, &k.ExpiresAt, &k.MaxUses, &k.Uses, &k.UpdatePolicy, &k.LastUsedAt)
		return k, err
	})
}

func (r machines) DeleteEnrollmentKey(ctx context.Context, id int64) (bool, error) {
	res, err := r.Exec(ctx, `DELETE FROM enrollment_keys WHERE id=$1`, id)
	return res.RowsAffected() == 1, err
}

func (r machines) UsableEnrollmentKey(ctx context.Context, id int64) (store.EnrollmentKeySecret, error) {
	var k store.EnrollmentKeySecret
	err := r.QueryRow(ctx, `SELECT secret_hash,created_by_user_id,max_uses,uses,update_policy FROM enrollment_keys WHERE id=$1 AND (expires_at IS NULL OR expires_at>`+nowSQL+`)`, id).Scan(&k.Hash, &k.CreatedBy, &k.MaxUses, &k.Uses, &k.UpdatePolicy)
	return k, notFound(err)
}

func (r machines) UseEnrollmentKey(ctx context.Context, id int64, counted bool) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE enrollment_keys SET uses=uses+CASE WHEN $2::boolean THEN 1 ELSE 0 END,last_used_at=`+nowSQL+` WHERE id=$1 AND (NOT $2::boolean OR max_uses IS NULL OR uses<max_uses)`, id, counted)
	return res.RowsAffected() == 1, err
}

func (r machines) InsertToken(ctx context.Context, machine int64, hash []byte) (int64, error) {
	var id int64
	err := r.QueryRow(ctx, `INSERT INTO machine_tokens(machine_id,secret_hash) VALUES($1,$2) RETURNING id`, machine, hash).Scan(&id)
	return id, err
}

func (r machines) Token(ctx context.Context, id int64) (int64, []byte, error) {
	var machine int64
	var stored []byte
	err := r.QueryRow(ctx, `SELECT t.machine_id,t.secret_hash FROM machine_tokens t JOIN machines m ON m.id=t.machine_id WHERE t.id=$1 AND m.removed_at IS NULL`, id).Scan(&machine, &stored)
	return machine, stored, notFound(err)
}

func (r machines) Touch(ctx context.Context, id int64, at time.Time, version, cli string) error {
	_, err := r.Exec(ctx, `UPDATE machines SET last_seen_at=CASE WHEN last_seen_at IS NULL OR last_seen_at<$2::timestamptz THEN $2::timestamptz ELSE last_seen_at END, version=CASE WHEN $3::text<>'' THEN $3::text ELSE version END, cli=CASE WHEN $4::text<>'' THEN $4::text ELSE cli END WHERE id=$1 AND id<>1 AND removed_at IS NULL`, id, at, version, cli)
	return err
}

func (r machines) MarkRemoved(ctx context.Context, id int64) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET removed_at=`+nowSQL+` WHERE id=$1 AND removed_at IS NULL`, id)
	return res.RowsAffected() > 0, err
}

func (r machines) DeleteTokens(ctx context.Context, machine int64) error {
	_, err := r.Exec(ctx, `DELETE FROM machine_tokens WHERE machine_id=$1`, machine)
	return err
}

func (r machines) Removed(ctx context.Context, id int64) ([]store.RemovedMachine, error) {
	rows, err := r.Query(ctx, `SELECT id,label,os,last_seen_at,removed_at FROM machines WHERE removed_at IS NOT NULL AND id<>1 AND ($1::bigint=0 OR id=$1::bigint) ORDER BY removed_at DESC, id DESC`, id)
	if err != nil {
		return nil, err
	}
	return collectRows(rows, func(r rowScanner) (store.RemovedMachine, error) {
		var m store.RemovedMachine
		err := r.Scan(&m.ID, &m.Label, &m.OS, &m.LastSeenAt, &m.RemovedAt)
		return m, err
	})
}

func (r machines) FingerprintOwner(ctx context.Context, fingerprint string) (store.FingerprintOwner, error) {
	var o store.FingerprintOwner
	err := r.QueryRow(ctx, `SELECT id,label,removed_at IS NOT NULL FROM machines WHERE fingerprint=$1 AND fingerprint<>''`, fingerprint).Scan(&o.ID, &o.Label, &o.Removed)
	return o, notFound(err)
}

func (r machines) ClearFingerprint(ctx context.Context, id int64) error {
	_, err := r.Exec(ctx, `UPDATE machines SET fingerprint='' WHERE id=$1`, id)
	return err
}

func (r machines) Restore(ctx context.Context, id int64, version, fingerprint string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET removed_at=NULL,last_seen_at=`+nowSQL+`,version=CASE WHEN $2::text<>'' THEN $2::text ELSE version END,fingerprint=CASE WHEN $3::text<>'' THEN $3::text ELSE fingerprint END WHERE id=$1 AND id<>1 AND removed_at IS NOT NULL`, id, version, fingerprint)
	if err != nil {
		return false, err
	}
	return res.RowsAffected() == 1, nil
}

func (r machines) SetOS(ctx context.Context, id int64, os string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET os=$2 WHERE id=$1 AND removed_at IS NULL AND os<>$2`, id, os)
	if err != nil {
		return false, err
	}
	return res.RowsAffected() == 1, nil
}

func (r machines) SetDistro(ctx context.Context, id int64, distro string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET distro=$2 WHERE id=$1 AND removed_at IS NULL AND distro<>$2`, id, distro)
	if err != nil {
		return false, err
	}
	return res.RowsAffected() == 1, nil
}

func (r machines) SetFormFactor(ctx context.Context, id int64, formFactor string) (bool, error) {
	res, err := r.Exec(ctx, `UPDATE machines SET form_factor=$2 WHERE id=$1 AND removed_at IS NULL AND form_factor<>$2`, id, formFactor)
	if err != nil {
		return false, err
	}
	return res.RowsAffected() == 1, nil
}
