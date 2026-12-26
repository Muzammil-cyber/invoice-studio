package export

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"

	"invoice-studio/api/internal/platform/storage"
)

// FormatVersion is the version of the export layout described in
// docs/data-export.md. It changes only when a file or field is renamed or
// removed; adding tables or columns keeps it.
const FormatVersion = 1

// Field kinds, as written in manifest.json.
const (
	KindUUID      = "uuid"
	KindText      = "text"
	KindInteger   = "integer"
	KindDecimal   = "decimal"
	KindBoolean   = "boolean"
	KindDate      = "date"
	KindTimestamp = "timestamp"
	KindJSON      = "json"
)

// Field describes one exported column.
type Field struct {
	Name        string `json:"name"`
	Type        string `json:"type" doc:"uuid, text, integer, decimal, boolean, date, timestamp or json"`
	Nullable    bool   `json:"nullable"`
	References  string `json:"references,omitempty"`
	Description string `json:"description,omitempty"`
}

// EntityManifest describes one exported table.
type EntityManifest struct {
	Name        string  `json:"name"`
	Description string  `json:"description"`
	JSON        string  `json:"json"`
	CSV         string  `json:"csv"`
	Rows        int64   `json:"rows"`
	Fields      []Field `json:"fields"`
}

// FileManifest describes one stored file copied into the archive.
type FileManifest struct {
	Path        string `json:"path"`
	FileID      string `json:"fileId"`
	Kind        string `json:"kind"`
	Filename    string `json:"filename"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
	SHA256      string `json:"sha256"`
	Missing     bool   `json:"missing,omitempty" doc:"The file's bytes were not found in storage"`
}

// ExcludedTable is a table that is deliberately not exported.
type ExcludedTable struct {
	Table  string `json:"table"`
	Reason string `json:"reason"`
}

// Manifest is manifest.json: what the archive contains.
type Manifest struct {
	Format           string            `json:"format"`
	FormatVersion    int               `json:"formatVersion"`
	AppVersion       string            `json:"appVersion"`
	MigrationVersion int64             `json:"migrationVersion"`
	CreatedAt        time.Time         `json:"createdAt"`
	Conventions      map[string]string `json:"conventions"`
	Entities         []EntityManifest  `json:"entities"`
	Files            []FileManifest    `json:"files"`
	Excluded         []ExcludedTable   `json:"excluded"`
}

// Summary counts what an export wrote.
type Summary struct {
	Tables int
	Rows   int64
	Files  int
}

// Querier runs read queries; a pgx.Tx (the export's snapshot) implements it.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// conventions is the short format description repeated in manifest.json.
var conventions = map[string]string{
	"encoding":   "UTF-8 everywhere",
	"json":       "json/<table>.json is an array of objects keyed by column name; null is null",
	"csv":        "csv/<table>.csv has a header row; null is an empty cell",
	"decimal":    "money, quantities and rates are decimal strings (e.g. \"950.00\"), never floating-point numbers",
	"date":       "YYYY-MM-DD",
	"timestamp":  "RFC 3339 in UTC, e.g. 2027-01-05T09:30:00.000000Z",
	"json_field": "JSON columns are embedded as JSON in .json files and as JSON text in .csv files",
	"csv_safety": "CSV text cells that start with = + - @, a tab or a carriage return are prefixed with ' so spreadsheets don't run them as formulas; the .json files hold the exact text",
	"files":      "stored files are in files/<file id>/<file name>; see the files table and manifest.files",
}

// Write streams a complete export into w as a ZIP archive. q must be a
// read-only snapshot (REPEATABLE READ) so every table is from the same moment.
func Write(ctx context.Context, w io.Writer, q Querier, store storage.Storage, appVersion string, migration int64, now time.Time) (Summary, error) {
	var sum Summary
	zw := zip.NewWriter(w)
	m := Manifest{
		Format: "invoice-studio-export", FormatVersion: FormatVersion, AppVersion: appVersion,
		MigrationVersion: migration, CreatedAt: now.UTC(), Conventions: conventions,
		Entities: []EntityManifest{}, Files: []FileManifest{}, Excluded: []ExcludedTable{},
	}
	tables, err := existingTables(ctx, q)
	if err != nil {
		return sum, err
	}
	for _, t := range tables {
		if why, ok := IsExcluded(t); ok {
			m.Excluded = append(m.Excluded, ExcludedTable{Table: t, Reason: why})
		}
	}
	present := map[string]bool{}
	for _, t := range tables {
		present[t] = true
	}
	for _, e := range Registry {
		if !present[e.Table] {
			continue // a table from a newer version, not in this database
		}
		em, err := writeEntity(ctx, zw, q, e)
		if err != nil {
			return sum, fmt.Errorf("export %s: %w", e.Table, err)
		}
		m.Entities = append(m.Entities, em)
		sum.Tables++
		sum.Rows += em.Rows
	}
	if present["files"] {
		files, err := writeFiles(ctx, zw, q, store)
		if err != nil {
			return sum, err
		}
		m.Files = files
		sum.Files = len(files)
	}
	if err := writeReadme(zw, m); err != nil {
		return sum, err
	}
	f, err := zw.Create("manifest.json")
	if err != nil {
		return sum, err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(m); err != nil {
		return sum, err
	}
	return sum, zw.Close()
}

func existingTables(ctx context.Context, q Querier) ([]string, error) {
	rows, err := q.Query(ctx, `SELECT table_name::text FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_type = 'BASE TABLE' ORDER BY table_name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// Tables returns every base table in the database (for tests and checks).
func Tables(ctx context.Context, q Querier) ([]string, error) { return existingTables(ctx, q) }

func kindOf(dataType string) string {
	switch dataType {
	case "uuid":
		return KindUUID
	case "smallint", "integer", "bigint":
		return KindInteger
	case "numeric":
		return KindDecimal
	case "boolean":
		return KindBoolean
	case "date":
		return KindDate
	case "timestamp with time zone", "timestamp without time zone":
		return KindTimestamp
	case "json", "jsonb":
		return KindJSON
	default:
		return KindText
	}
}

// genericDescriptions explain columns that mean the same in every table.
var genericDescriptions = map[string]string{
	"id":          "Unique id of the record",
	"created_at":  "When the record was created",
	"updated_at":  "When the record was last changed",
	"archived_at": "When the record was archived (hidden from lists); empty when active",
	"voided_at":   "When the record was voided; empty when it is not",
	"void_reason": "Why the record was voided",
	"currency":    "ISO 4217 currency code",
	"position":    "Order within its parent, from 0",
}

// columns reads an entity's exported columns, in table order.
func columns(ctx context.Context, q Querier, e Entity) ([]Field, error) {
	rows, err := q.Query(ctx, `
		SELECT c.column_name::text, c.data_type::text, c.is_nullable = 'YES',
		       COALESCE((SELECT cf.relname::text
		                 FROM pg_constraint con
		                 JOIN pg_class cl ON cl.oid = con.conrelid
		                 JOIN pg_class cf ON cf.oid = con.confrelid
		                 JOIN pg_attribute a ON a.attrelid = con.conrelid AND a.attnum = con.conkey[1]
		                 WHERE con.contype = 'f' AND cardinality(con.conkey) = 1
		                   AND cl.relname = c.table_name AND a.attname = c.column_name
		                 LIMIT 1), '')
		FROM information_schema.columns c
		WHERE c.table_schema = current_schema() AND c.table_name = $1
		ORDER BY c.ordinal_position`, e.Table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	omit := map[string]bool{}
	for _, o := range e.Omit {
		omit[o] = true
	}
	var out []Field
	for rows.Next() {
		var name, dataType, ref string
		var nullable bool
		if err := rows.Scan(&name, &dataType, &nullable, &ref); err != nil {
			return nil, err
		}
		if omit[name] {
			continue
		}
		f := Field{Name: name, Type: kindOf(dataType), Nullable: nullable, References: ref}
		switch {
		case e.Fields[name] != "":
			f.Description = e.Fields[name]
		case genericDescriptions[name] != "":
			f.Description = genericDescriptions[name]
		case ref != "":
			f.Description = "Id of a row in " + ref
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// selectList casts every column to text in a stable, documented format.
func selectList(fields []Field) string {
	parts := make([]string, len(fields))
	for i, f := range fields {
		col := pgx.Identifier{f.Name}.Sanitize()
		switch f.Type {
		case KindDate:
			parts[i] = "to_char(" + col + ", 'YYYY-MM-DD')"
		case KindTimestamp:
			parts[i] = "to_char(" + col + " AT TIME ZONE 'UTC', 'YYYY-MM-DD\"T\"HH24:MI:SS.US\"Z\"')"
		default:
			parts[i] = col + "::text"
		}
	}
	return strings.Join(parts, ", ")
}

func primaryKey(ctx context.Context, q Querier, table string) ([]string, error) {
	rows, err := q.Query(ctx, `
		SELECT a.attname::text
		FROM pg_index i
		JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
		WHERE i.indrelid = to_regclass($1) AND i.indisprimary
		ORDER BY array_position(i.indkey::int2[], a.attnum)`, pgx.Identifier{table}.Sanitize())
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func entityQuery(ctx context.Context, q Querier, e Entity, fields []Field) (pgx.Rows, error) {
	pk, err := primaryKey(ctx, q, e.Table)
	if err != nil {
		return nil, err
	}
	sql := "SELECT " + selectList(fields) + " FROM " + pgx.Identifier{e.Table}.Sanitize()
	if len(pk) > 0 {
		for i, c := range pk {
			pk[i] = pgx.Identifier{c}.Sanitize()
		}
		sql += " ORDER BY " + strings.Join(pk, ", ")
	}
	return q.Query(ctx, sql)
}

func writeEntity(ctx context.Context, zw *zip.Writer, q Querier, e Entity) (EntityManifest, error) {
	fields, err := columns(ctx, q, e)
	if err != nil {
		return EntityManifest{}, err
	}
	em := EntityManifest{
		Name: e.Table, Description: e.Description, Fields: fields,
		JSON: "json/" + e.Table + ".json", CSV: "csv/" + e.Table + ".csv",
	}

	// JSON: an array of objects, written row by row.
	jf, err := zw.Create(em.JSON)
	if err != nil {
		return em, err
	}
	rows, err := entityQuery(ctx, q, e, fields)
	if err != nil {
		return em, err
	}
	keys := make([][]byte, len(fields))
	for i, f := range fields {
		keys[i], _ = json.Marshal(f.Name)
	}
	vals := make([]*string, len(fields))
	ptrs := make([]any, len(fields))
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	buf := make([]byte, 0, 4096)
	if _, err := io.WriteString(jf, "["); err != nil {
		rows.Close()
		return em, err
	}
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			rows.Close()
			return em, err
		}
		buf = buf[:0]
		if em.Rows > 0 {
			buf = append(buf, ',')
		}
		buf = append(buf, "\n  {"...)
		for i, f := range fields {
			if i > 0 {
				buf = append(buf, ", "...)
			}
			buf = append(buf, keys[i]...)
			buf = append(buf, ": "...)
			buf = appendJSONValue(buf, f.Type, vals[i])
		}
		buf = append(buf, '}')
		if _, err := jf.Write(buf); err != nil {
			rows.Close()
			return em, err
		}
		em.Rows++
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return em, err
	}
	end := "]\n"
	if em.Rows > 0 {
		end = "\n]\n"
	}
	if _, err := io.WriteString(jf, end); err != nil {
		return em, err
	}

	// CSV: same rows, same order, from the same snapshot.
	cf, err := zw.Create(em.CSV)
	if err != nil {
		return em, err
	}
	cols := make([]CSVColumn, len(fields))
	for i, f := range fields {
		cols[i] = CSVColumn{Name: f.Name, Text: f.Type == KindText || f.Type == KindJSON}
	}
	cw, err := NewCSVWriter(cf, cols)
	if err != nil {
		return em, err
	}
	rows, err = entityQuery(ctx, q, e, fields)
	if err != nil {
		return em, err
	}
	defer rows.Close()
	rec := make([]string, len(fields))
	for rows.Next() {
		if err := rows.Scan(ptrs...); err != nil {
			return em, err
		}
		for i, v := range vals {
			rec[i] = ""
			if v != nil {
				rec[i] = *v
			}
		}
		if err := cw.Write(rec); err != nil {
			return em, err
		}
	}
	if err := rows.Err(); err != nil {
		return em, err
	}
	return em, cw.Flush()
}

func appendJSONValue(buf []byte, kind string, v *string) []byte {
	if v == nil {
		return append(buf, "null"...)
	}
	switch kind {
	case KindInteger, KindJSON:
		return append(buf, *v...)
	case KindBoolean:
		if *v == "true" {
			return append(buf, "true"...)
		}
		return append(buf, "false"...)
	default:
		b, _ := json.Marshal(*v) // a string: cannot fail
		return append(buf, b...)
	}
}

// safeName makes a stored file's name safe to use inside the archive.
func safeName(name string) string {
	name = path.Base(strings.ReplaceAll(name, "\\", "/"))
	var b strings.Builder
	for _, r := range name {
		switch {
		case unicode.IsControl(r), r == '/', r == ':':
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Trim(b.String(), ". ")
	if r := []rune(out); len(r) > 120 {
		out = string(r[len(r)-120:])
	}
	if out == "" {
		out = "file"
	}
	return out
}

func writeFiles(ctx context.Context, zw *zip.Writer, q Querier, store storage.Storage) ([]FileManifest, error) {
	rows, err := q.Query(ctx, `SELECT id::text, kind, filename, content_type, size_bytes, sha256, storage_key FROM files ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	type fileRow struct {
		FileManifest
		key string
	}
	var list []fileRow
	for rows.Next() {
		var r fileRow
		if err := rows.Scan(&r.FileID, &r.Kind, &r.Filename, &r.ContentType, &r.SizeBytes, &r.SHA256, &r.key); err != nil {
			rows.Close()
			return nil, err
		}
		r.Path = "files/" + r.FileID + "/" + safeName(r.Filename)
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]FileManifest, 0, len(list))
	for _, r := range list {
		fm := r.FileManifest
		if store == nil {
			fm.Missing = true
			out = append(out, fm)
			continue
		}
		src, err := store.Open(ctx, r.key)
		if errors.Is(err, storage.ErrNotFound) {
			fm.Missing = true
			out = append(out, fm)
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("open file %s: %w", r.FileID, err)
		}
		dst, err := zw.Create(fm.Path)
		if err != nil {
			_ = src.Close()
			return nil, err
		}
		h := sha256.New()
		n, err := io.Copy(io.MultiWriter(dst, h), src)
		_ = src.Close()
		if err != nil {
			return nil, fmt.Errorf("copy file %s: %w", r.FileID, err)
		}
		fm.SizeBytes = n
		fm.SHA256 = hexSum(h)
		out = append(out, fm)
	}
	return out, nil
}

func hexSum(h hash.Hash) string { return hex.EncodeToString(h.Sum(nil)) }

func writeReadme(zw *zip.Writer, m Manifest) error {
	f, err := zw.Create("README.md")
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Invoice Studio data export\n\n")
	fmt.Fprintf(&b, "Created %s by Invoice Studio %s (database version %d). Format version %d.\n\n",
		m.CreatedAt.Format(time.RFC3339), m.AppVersion, m.MigrationVersion, m.FormatVersion)
	b.WriteString("This archive holds everything you stored in Invoice Studio, in open formats you can use without it.\n" +
		"Each table is here twice: as JSON (`json/<table>.json`) and as CSV (`csv/<table>.csv`). " +
		"`manifest.json` describes every file and field in a machine-readable way.\n\n")
	b.WriteString("## Conventions\n\n")
	for _, k := range []string{"encoding", "json", "csv", "decimal", "date", "timestamp", "json_field", "csv_safety", "files"} {
		fmt.Fprintf(&b, "- **%s**: %s\n", k, m.Conventions[k])
	}
	b.WriteString("\nNo secrets are included: no password hash, no session tokens, no API keys, and no AI request or response bodies.\n\n")
	b.WriteString("## Tables\n\n")
	for _, e := range m.Entities {
		fmt.Fprintf(&b, "### %s (%s rows)\n\n%s\n\n", e.Name, strconv.FormatInt(e.Rows, 10), e.Description)
		b.WriteString("| Field | Type | Empty allowed | Notes |\n| --- | --- | --- | --- |\n")
		for _, f := range e.Fields {
			notes := f.Description
			if f.References != "" && !strings.Contains(notes, f.References) {
				notes = strings.TrimSpace(notes + " (references " + f.References + ")")
			}
			fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", f.Name, f.Type, yesNo(f.Nullable), strings.ReplaceAll(notes, "|", "\\|"))
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "## Files\n\n%d stored files are under `files/<file id>/<file name>`.", len(m.Files))
	missing := 0
	for _, f := range m.Files {
		if f.Missing {
			missing++
		}
	}
	if missing > 0 {
		fmt.Fprintf(&b, " %d listed files were not found in storage and are marked `missing` in manifest.json.", missing)
	}
	b.WriteString("\n\n## Not included\n\n")
	for _, x := range m.Excluded {
		fmt.Fprintf(&b, "- `%s`: %s\n", x.Table, x.Reason)
	}
	_, err = io.WriteString(f, b.String())
	return err
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}
