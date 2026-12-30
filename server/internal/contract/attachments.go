package contract

// Attachment is an image's metadata (bytes via AttachmentData).
type Attachment struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	MimeType  string `json:"mimeType"`
	SizeBytes int    `json:"sizeBytes"`
}

// MaxTaskAttachments is the per-task (and per-follow-up) image limit.
const MaxTaskAttachments = 8

// MaxAttachmentBytes is the per-image size limit.
const MaxAttachmentBytes = 10 << 20

// AttachmentMimeTypes are the accepted image types.
var AttachmentMimeTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}
