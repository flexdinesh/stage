package db

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/flexdinesh/stage/server/internal/db/store"
)

// MaxTaskAttachments is the per-task (and per-follow-up) image limit.
const MaxTaskAttachments = 8

// MaxAttachmentBytes is the per-image size limit.
const MaxAttachmentBytes = 10 << 20

// AttachmentMimeTypes are the accepted image types.
var AttachmentMimeTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

type (
	Attachment       = store.Attachment
	AttachmentData   = store.AttachmentData
	AttachmentParent = store.AttachmentParent
)

// Images follow their parent (ADR 0033 "Evidence", docs/storage.md "Scoped
// evidence", #897). Under a work viewer (Teams v1) a task's or schedule's
// image is visible to whoever sees that task or schedule, and a staged
// upload only to its uploader (and the uploader's agents) in its team; an
// unattributed staged upload (legacy) to no one until the sweep removes it.
// Without a viewer nothing changes.

// errNoUploader: a Teams upload has no account to be staged for.
var errNoUploader = Invalid("uploads need a person, or their agent, in a team. An agent on a private socket needs its person's team agent credential (STAGE_AGENT_CREDENTIAL_FILE)")

func attachmentNotFound(id int64) error { return fmt.Errorf("attachment %d: %w", id, ErrNotFound) }

// authorizeAttachment is image id's parent once the viewer (if any) may see
// it; a hidden image reads as absent, naming nothing about its parent.
func authorizeAttachment(ctx context.Context, tx store.Tx, id int64) (AttachmentParent, error) {
	p, err := tx.Attachments().Parent(ctx, id)
	if err != nil {
		return p, err
	}
	if _, ok := WorkViewerFrom(ctx); !ok {
		return p, nil
	}
	switch {
	case p.TaskID != nil:
		_, err = VisibleWork(ctx, tx, WorkTask, *p.TaskID)
	case p.ScheduleID != nil:
		_, err = VisibleWork(ctx, tx, WorkSchedule, *p.ScheduleID)
	default:
		err = ownStaged(ctx, tx, p)
	}
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return p, attachmentNotFound(id)
		}
		return p, err
	}
	return p, nil
}

// ownStaged: staged parent p was uploaded by the viewer in the viewer's
// team (membership rechecked in tx); ErrNotFound otherwise.
func ownStaged(ctx context.Context, tx store.Tx, p AttachmentParent) error {
	v, _ := WorkViewerFrom(ctx)
	if _, err := currentScope(ctx, tx, v); err != nil {
		return err
	}
	if p.StagedTeamID == nil || p.StagedUploaderID == nil || *p.StagedTeamID != v.TeamID {
		return ErrNotFound
	}
	if !v.System && (v.AccountID == 0 || *p.StagedUploaderID != v.AccountID) {
		return ErrNotFound
	}
	return nil
}

// checkStaged: under a viewer, every staged image among ids (except fresh
// copies made in this transaction) is the viewer's own staged upload. It
// runs before any write, so a mixed batch changes nothing.
func checkStaged(ctx context.Context, tx store.Tx, ids []int64, fresh []int64, refusal error) error {
	if _, ok := WorkViewerFrom(ctx); !ok {
		return nil
	}
	for _, id := range ids {
		if slices.Contains(fresh, id) {
			continue
		}
		p, err := tx.Attachments().Parent(ctx, id)
		if errors.Is(err, ErrNotFound) {
			return refusal
		}
		if err != nil {
			return err
		}
		if !p.Staged() {
			// Usable decides images an owner already has.
			continue
		}
		if err := ownStaged(ctx, tx, p); err != nil {
			if errors.Is(err, ErrNotFound) {
				return refusal
			}
			return err
		}
	}
	return nil
}

// CreateAttachment stores a staged (unattached) image. Under a viewer it is
// staged for the viewer's team and account.
func (s *Store) CreateAttachment(ctx context.Context, name, mimeType string, data []byte) (Attachment, error) {
	return write(ctx, s, func(tx store.Tx) (Attachment, error) {
		v, scoped := WorkViewerFrom(ctx)
		if scoped {
			if v.AccountID == 0 || v.System {
				return Attachment{}, errNoUploader
			}
			if _, err := currentScope(ctx, tx, v); err != nil {
				return Attachment{}, err
			}
		}
		a, err := tx.Attachments().Create(ctx, name, mimeType, data)
		if err != nil || !scoped {
			return a, err
		}
		return a, tx.Attachments().ScopeStaged(ctx, a.ID, v.TeamID, v.AccountID)
	})
}

// GetAttachment returns one image with its bytes.
func (s *Store) GetAttachment(ctx context.Context, id int64) (AttachmentData, error) {
	return read(ctx, s, func(tx store.Tx) (AttachmentData, error) {
		if _, err := authorizeAttachment(ctx, tx, id); err != nil {
			return AttachmentData{}, err
		}
		return tx.Attachments().Get(ctx, id)
	})
}

// DeleteAttachment removes a staged image, or one of a backlog task's images
// (Conflict once the task has left backlog).
func (s *Store) DeleteAttachment(ctx context.Context, id int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		p, err := authorizeAttachment(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.TaskState != nil && *p.TaskState != StateBacklog {
			return Conflict("task is %s: images are read-only outside backlog", *p.TaskState)
		}
		return tx.Attachments().Delete(ctx, id)
	})
}

// TaskAttachments returns a task's images with bytes, in upload order.
func (s *Store) TaskAttachments(ctx context.Context, taskID int64) ([]AttachmentData, error) {
	return read(ctx, s, func(tx store.Tx) ([]AttachmentData, error) {
		if err := guardWork(ctx, tx, WorkTask, taskID); err != nil {
			return nil, err
		}
		return tx.Attachments().ForTask(ctx, taskID)
	})
}

// StagedAttachments returns the staged images ids (in ids order); Invalid
// when any is unknown, already attached or (under a viewer) not the
// viewer's own upload. Nothing is returned for a mixed list.
func (s *Store) StagedAttachments(ctx context.Context, ids []int64) ([]AttachmentData, error) {
	rows, err := read(ctx, s, func(tx store.Tx) ([]AttachmentData, error) {
		if err := checkStaged(ctx, tx, ids, nil, errNotPending); err != nil {
			return nil, err
		}
		return tx.Attachments().Staged(ctx, ids)
	})
	if err != nil {
		return nil, err
	}
	out := make([]AttachmentData, 0, len(ids))
	for _, id := range ids {
		i := slices.IndexFunc(rows, func(a AttachmentData) bool { return a.ID == id })
		if i < 0 {
			return nil, Invalid("attachment %d is not a pending upload", id)
		}
		out = append(out, rows[i])
	}
	return out, nil
}

var errNotPending = Invalid("an attachment is not a pending upload")

// DeleteStagedAttachments removes staged images (after a follow-up sent them).
func (s *Store) DeleteStagedAttachments(ctx context.Context, ids []int64) error {
	return s.e.Write(ctx, func(tx store.Tx) error {
		if err := checkStaged(ctx, tx, ids, nil, errNotPending); err != nil {
			return err
		}
		return tx.Attachments().DeleteStaged(ctx, ids)
	})
}

// SweepStagedAttachments removes staged images older than age.
func (s *Store) SweepStagedAttachments(ctx context.Context, age time.Duration) (int64, error) {
	return write(ctx, s, func(tx store.Tx) (int64, error) { return tx.Attachments().SweepStaged(ctx, time.Now().Add(-age)) })
}

var errUnusableImage = Invalid("unknown or already attached image in attachmentIds")

// setOwned makes ids the owner's exact image set: staged ids are attached,
// the owner's images not in ids are deleted. Invalid when an id is neither
// staged nor the owner's, when (under a viewer) a staged id is not the
// viewer's own upload, or when more than MaxTaskAttachments.
func setOwned(ctx context.Context, tx store.Tx, owner store.AttachmentOwner, ownerID int64, ids []int64) error {
	return setOwnedFresh(ctx, tx, owner, ownerID, ids, nil)
}

// setOwnedFresh is setOwned where fresh are copies made in this transaction
// (never another person's upload).
func setOwnedFresh(ctx context.Context, tx store.Tx, owner store.AttachmentOwner, ownerID int64, ids, fresh []int64) error {
	ids = uniqueIDs(ids)
	if len(ids) > MaxTaskAttachments {
		return Invalid("at most %d images per task", MaxTaskAttachments)
	}
	if err := checkStaged(ctx, tx, ids, fresh, errUnusableImage); err != nil {
		return err
	}
	usable, err := tx.Attachments().Usable(ctx, owner, ownerID, ids)
	if err != nil {
		return err
	}
	if usable != len(ids) {
		return errUnusableImage
	}
	return tx.Attachments().SetOwned(ctx, owner, ownerID, ids)
}

func attachDuplicateImages(ctx context.Context, tx store.Tx, source, target int64, ids []int64) error {
	ids = uniqueIDs(ids)
	if len(ids) > MaxTaskAttachments {
		return Invalid("at most %d images per task", MaxTaskAttachments)
	}
	attachments := tx.Attachments()
	if err := checkStaged(ctx, tx, ids, nil, errUnusableImage); err != nil {
		return err
	}
	usable, err := attachments.Usable(ctx, store.OwnerTask, source, ids)
	if err != nil {
		return err
	}
	if usable != len(ids) {
		return errUnusableImage
	}
	var fresh []int64
	for i, id := range ids {
		image, err := attachments.Get(ctx, id)
		if err != nil {
			return err
		}
		if image.TaskID == nil {
			continue
		}
		if *image.TaskID != source {
			return Invalid("image %d does not belong to the source task", id)
		}
		copy, err := attachments.Create(ctx, image.Name, image.MimeType, image.Data)
		if err != nil {
			return err
		}
		ids[i] = copy.ID
		fresh = append(fresh, copy.ID)
	}
	return setOwnedFresh(ctx, tx, store.OwnerTask, target, ids, fresh)
}

func uniqueIDs(ids []int64) []int64 {
	out := make([]int64, 0, len(ids))
	for _, id := range ids {
		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}
