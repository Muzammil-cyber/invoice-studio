// Package files saves and loads file bytes together with their metadata row.
package files

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path"

	"github.com/google/uuid"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/platform/storage"
)

// Kinds of stored files.
const (
	KindLogo       = "logo"
	KindInvoicePDF = "invoice_pdf"
)

// Save stores data and records it in the files table. ext is like ".png".
// q may be a transaction's Queries; storage is written first, so a failed
// transaction can leave an unreferenced blob but never a row without bytes.
func Save(ctx context.Context, q *dbq.Queries, store storage.Storage, kind, filename, contentType, ext string, data []byte) (dbq.File, error) {
	sum := sha256.Sum256(data)
	key := path.Join(kind+"s", uuid.NewString()+ext)
	if err := store.Put(ctx, key, bytes.NewReader(data)); err != nil {
		return dbq.File{}, fmt.Errorf("store file: %w", err)
	}
	return q.CreateFile(ctx, dbq.CreateFileParams{
		Kind:        kind,
		Filename:    filename,
		ContentType: contentType,
		SizeBytes:   int64(len(data)),
		Sha256:      hex.EncodeToString(sum[:]),
		StorageKey:  key,
	})
}

// Load returns a file's metadata and bytes.
func Load(ctx context.Context, q *dbq.Queries, store storage.Storage, id uuid.UUID) (dbq.File, []byte, error) {
	f, err := q.GetFile(ctx, id)
	if err != nil {
		return dbq.File{}, nil, err
	}
	r, err := store.Open(ctx, f.StorageKey)
	if err != nil {
		return dbq.File{}, nil, err
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(r)
	return f, data, err
}
