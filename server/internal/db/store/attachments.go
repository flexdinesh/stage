package store

import (
	"context"
	"time"
)

// Attachment is an image's metadata (bytes via AttachmentData).
type Attachment struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	MimeType  string `json:"mimeType"`
	SizeBytes int    `json:"sizeBytes"`
}

// AttachmentData is an image with its bytes.
type AttachmentData struct {
	Attachment
	TaskID *int64
	Data   []byte
}

// AttachmentParent is what owns an image: a task (with its state), a
// schedule, or neither (a staged upload). A staged upload's team and
// uploader are nil when unattributed (written before Teams v1 or by a
// legacy path).
type AttachmentParent struct {
	TaskID           *int64
	TaskState        *TaskState
	ScheduleID       *int64
	StagedTeamID     *int64
	StagedUploaderID *int64
}

// Staged: no task or schedule owns the image.
func (p AttachmentParent) Staged() bool { return p.TaskID == nil && p.ScheduleID == nil }

// AttachmentOwner is what an attachment can belong to. Staged = no owner.
type AttachmentOwner int

const (
	OwnerTask AttachmentOwner = iota
	OwnerSchedule
)

// Attachments is the image repository.
type Attachments interface {
	// Create stores a staged (unowned) image.
	Create(ctx context.Context, name, mimeType string, data []byte) (Attachment, error)
	Get(ctx context.Context, id int64) (AttachmentData, error)
	// Parent is what owns image id (ErrNotFound for an unknown image).
	Parent(ctx context.Context, id int64) (AttachmentParent, error)
	// ScopeStaged binds staged image id to its team and uploader (Teams v1,
	// docs/storage.md "Scoped evidence").
	ScopeStaged(ctx context.Context, id, teamID, uploaderID int64) error
	Delete(ctx context.Context, id int64) error
	// ForTask returns a task's images with bytes, in upload order.
	ForTask(ctx context.Context, taskID int64) ([]AttachmentData, error)
	// Staged returns the staged images among ids (any order).
	Staged(ctx context.Context, ids []int64) ([]AttachmentData, error)
	DeleteStaged(ctx context.Context, ids []int64) error
	// SweepStaged deletes staged images created before t.
	SweepStaged(ctx context.Context, before time.Time) (int64, error)
	// Usable counts the ids that are staged or already the owner's.
	Usable(ctx context.Context, owner AttachmentOwner, ownerID int64, ids []int64) (int, error)
	// SetOwned deletes the owner's images not in ids and attaches the
	// staged ones among ids.
	SetOwned(ctx context.Context, owner AttachmentOwner, ownerID int64, ids []int64) error
	// CopyToTask copies the owner's images onto task dst, in upload order.
	CopyToTask(ctx context.Context, owner AttachmentOwner, ownerID, dst int64) error
}
