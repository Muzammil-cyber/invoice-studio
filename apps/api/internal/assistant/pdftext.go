package assistant

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/ledongthuc/pdf"
)

// Limits for documents. Document text is untrusted input: it is only ever
// read as text, never executed or followed.
const (
	MaxDocumentBytes = 10 << 20 // uploaded PDF size
	MaxDocumentPages = 50
	MaxDocumentChars = 60000 // text sent to the model
	pdfTimeout       = 20 * time.Second
)

// ErrScannedPDF means a PDF has no text layer (usually a scan or photo).
var ErrScannedPDF = errors.New("this PDF has no selectable text, so it looks like a scan or an image. Scanned documents aren't supported: upload the original digital PDF, or paste the text instead")

// PDFText extracts the text of a digital PDF with a pure-Go reader. It
// enforces size, page and time limits, and returns ErrScannedPDF when there
// is no text to read.
func PDFText(ctx context.Context, data []byte) (text string, pages int, err error) {
	if len(data) > MaxDocumentBytes {
		return "", 0, fmt.Errorf("the PDF is larger than %d MB. Upload a smaller file or paste the relevant text", MaxDocumentBytes>>20)
	}
	if !bytes.HasPrefix(bytes.TrimLeft(data[:min(len(data), 1024)], "\x00\t\r\n "), []byte("%PDF-")) {
		return "", 0, errors.New("this file isn't a PDF. Upload a .pdf file or paste the text")
	}
	type result struct {
		text  string
		pages int
		err   error
	}
	ch := make(chan result, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				ch <- result{err: errors.New("this PDF couldn't be read; it may be damaged. Paste the text instead")}
			}
		}()
		t, n, err := extractPDF(data)
		ch <- result{t, n, err}
	}()
	ctx, cancel := context.WithTimeout(ctx, pdfTimeout)
	defer cancel()
	select {
	case r := <-ch:
		return r.text, r.pages, r.err
	case <-ctx.Done():
		return "", 0, errors.New("reading this PDF took too long. Paste the relevant text instead")
	}
}

func extractPDF(data []byte) (string, int, error) {
	r, err := pdf.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		if errors.Is(err, pdf.ErrInvalidPassword) {
			return "", 0, errors.New("this PDF is password-protected. Remove the password, or paste the text instead")
		}
		return "", 0, errors.New("this PDF couldn't be read; it may be damaged. Paste the text instead")
	}
	n := r.NumPage()
	if n > MaxDocumentPages {
		return "", n, fmt.Errorf("the PDF has %d pages; the limit is %d. Upload only the relevant pages, or paste the text", n, MaxDocumentPages)
	}
	var b strings.Builder
	for i := 1; i <= n; i++ {
		t, err := r.Page(i).GetPlainText(nil) // nil: use this page's own fonts
		if err != nil {
			continue
		}
		for _, line := range strings.Split(t, "\n") {
			if l := strings.TrimSpace(strings.ToValidUTF8(line, "")); l != "" {
				b.WriteString(l)
				b.WriteByte('\n')
			}
		}
		b.WriteByte('\n')
		if b.Len() > MaxDocumentChars*2 {
			break
		}
	}
	text := strings.TrimSpace(b.String())
	if len(strings.Fields(text)) < 3 {
		return "", n, ErrScannedPDF
	}
	return text, n, nil
}
