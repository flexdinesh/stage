package sqlite

import (
	"context"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

type publications struct{ *runner }

func (t *tx) Publications() store.Publications { return publications{t.r} }

const publicationColumns = `p.id,p.task_id,p.attempt,p.revision,p.version,p.source,p.summary,p.links,p.pr_url,p.commit_sha,p.created_at`

// publicationJSON is a pinned publication as one JSON value (NULL: none).
const publicationJSON = `(SELECT json_object('id',p.id,'taskId',p.task_id,'attempt',p.attempt,'revision',p.revision,'version',p.version,'source',p.source,'summary',p.summary,'links',json(p.links),'prUrl',p.pr_url,'commit',p.commit_sha,'createdAt',p.created_at) FROM task_publications p WHERE p.id=a.publication_id)`

func scanPublication(r rowScanner) (store.Publication, error) {
	var p store.Publication
	err := r.Scan(&p.ID, &p.TaskID, &p.Attempt, &p.Revision, &p.Version, &p.Source, &p.Summary, &p.Links, &p.PRURL, &p.Commit, &p.CreatedAt)
	return p, notFound(err)
}

func (r publications) Insert(ctx context.Context, p store.NewPublication) (store.Publication, error) {
	return scanPublication(r.QueryRow(ctx, `INSERT INTO task_publications(task_id,attempt,revision,version,source,summary,links,pr_url,commit_sha,created_at)
 VALUES($1,$2,(SELECT COALESCE(max(revision),0)+1 FROM task_publications WHERE task_id=$1),$3,$4,$5,$6,$7,$8,`+nowSQL+`)
 RETURNING id,task_id,attempt,revision,version,source,summary,links,pr_url,commit_sha,created_at`,
		p.TaskID, p.Attempt, p.Version, p.Source, p.Summary, jsonArray(p.Links), p.PRURL, p.Commit))
}

func (r publications) Latest(ctx context.Context, id int64) (store.Publication, error) {
	return scanPublication(r.QueryRow(ctx, `SELECT `+publicationColumns+` FROM task_publications p WHERE p.task_id=$1 ORDER BY p.revision DESC LIMIT 1`, id))
}

func (r publications) LatestFor(ctx context.Context, ids []int64) (map[int64]store.Publication, error) {
	out := map[int64]store.Publication{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.Query(ctx, `SELECT `+publicationColumns+` FROM task_publications p
 WHERE p.task_id IN (SELECT value FROM json_each($1))
 AND p.revision=(SELECT max(revision) FROM task_publications l WHERE l.task_id=p.task_id)`, jsonArray(ids))
	if err != nil {
		return nil, err
	}
	list, err := collectRows(rows, scanPublication)
	for _, p := range list {
		out[p.TaskID] = p
	}
	return out, err
}

func (r publications) Pin(ctx context.Context, acceptanceID, publicationID int64) error {
	_, err := r.Exec(ctx, `UPDATE task_acceptances SET publication_id=$2 WHERE id=$1`, acceptanceID, publicationID)
	return err
}
