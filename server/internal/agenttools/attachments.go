package agenttools

import "context"

// AttachmentIDArgs names one image attachment.
type AttachmentIDArgs struct {
	ID int64 `json:"id" jsonschema:"attachment id (get_task or schedule_show attachments, or a staged upload)"`
}

func (o *Ops) DeleteAttachment(ctx context.Context, a AttachmentIDArgs) (DeletedOut, error) {
	err := o.Client.DeleteAttachment(ctx, a.ID)
	return DeletedOut{Deleted: err == nil, ID: a.ID}, err
}
