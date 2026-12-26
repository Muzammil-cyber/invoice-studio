package work

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/google/uuid"
)

// MaxAttachmentBytes is the largest contract or receipt file accepted.
const MaxAttachmentBytes = 10 << 20

// MaxAttachments is how many files one contract or expense can hold.
const MaxAttachments = 20

// KindAttachment is the files.kind for contract files and receipts.
const KindAttachment = "attachment"

// ErrAttachment is wrapped by every reason an upload is refused; its message
// says how to fix the file.
var ErrAttachment = errors.New("attachment refused")

// WorkAttachment is a stored file attached to a contract or an expense.
type WorkAttachment struct {
	ID          string    `json:"id" format:"uuid"`
	Filename    string    `json:"filename"`
	ContentType string    `json:"contentType" enum:"application/pdf,image/png,image/jpeg"`
	SizeBytes   int64     `json:"sizeBytes"`
	URL         string    `json:"url" doc:"Download link (GET /api/v1/files/{id})"`
	AddedAt     time.Time `json:"addedAt"`
}

// Attachment is an upload that passed the checks, ready to store.
type Attachment struct {
	Filename    string
	ContentType string
	Ext         string
	Data        []byte
}

// PrepareAttachment checks an upload by its content, never its name or the
// type the browser claimed: only PDF, PNG and JPEG files are accepted (no SVG,
// HTML or anything a browser could run), at most MaxAttachmentBytes.
func PrepareAttachment(name string, data []byte) (Attachment, error) {
	if len(data) == 0 {
		return Attachment{}, fmt.Errorf("%w: the file is empty; choose the PDF, PNG or JPEG again", ErrAttachment)
	}
	if len(data) > MaxAttachmentBytes {
		return Attachment{}, fmt.Errorf("%w: the file is larger than 10 MB; upload a smaller scan or export", ErrAttachment)
	}
	var ct, ext string
	switch {
	case bytes.HasPrefix(data, []byte("%PDF-")):
		ct, ext = "application/pdf", ".pdf"
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		ct, ext = "image/png", ".png"
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		ct, ext = "image/jpeg", ".jpg"
	default:
		return Attachment{}, fmt.Errorf("%w: only PDF, PNG and JPEG files can be attached; save the file in one of those formats", ErrAttachment)
	}
	// A second opinion from the standard sniffer guards against polyglots that
	// merely start with a magic number.
	if sniff := http.DetectContentType(data); sniff != ct {
		return Attachment{}, fmt.Errorf("%w: this file doesn't look like a real %s; export it again and retry", ErrAttachment, strings.TrimPrefix(ext, "."))
	}
	return Attachment{Filename: safeFilename(name, ext), ContentType: ct, Ext: ext, Data: data}, nil
}

// safeFilename keeps a readable version of the uploaded name with the
// extension that matches the content.
func safeFilename(name, ext string) string {
	base := path.Base(strings.ReplaceAll(name, `\`, "/"))
	base = strings.TrimSuffix(base, path.Ext(base))
	var b strings.Builder
	for _, r := range base {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`"/\;<>`, r) {
			continue
		}
		b.WriteRune(r)
	}
	s := strings.TrimSpace(b.String())
	if s == "" || s == "." || s == ".." {
		s = "attachment"
	}
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100])
	}
	return s + ext
}

func fileURL(id uuid.UUID) string { return "/api/v1/files/" + id.String() }

func attachmentToAPI(id uuid.UUID, filename, contentType string, size int64, added time.Time) WorkAttachment {
	return WorkAttachment{ID: id.String(), Filename: filename, ContentType: contentType, SizeBytes: size, URL: fileURL(id), AddedAt: added}
}
