// Package templates resolves invoice designs by id: the built-in templates in
// internal/design and the owner's saved templates in the database. Saved
// templates are versioned; every save adds a version and old ones are kept.
package templates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/platform/database"
)

// MaxNameLength matches design.Spec.Name.
const MaxNameLength = 80

var (
	// ErrNotFound means no built-in or saved template has the id.
	ErrNotFound = errors.New("template not found")
	// ErrBuiltin means a built-in template was asked to change; save a copy instead.
	ErrBuiltin = errors.New("built-in templates can't be changed; save a copy instead")
	// ErrVersionNotFound means the saved template has no such version.
	ErrVersionNotFound = errors.New("template version not found")
	// ErrCurrentVersion means a restore asked for the version already current.
	ErrCurrentVersion = errors.New("that version is already the current one")
)

// How a version was made.
const (
	SourceSave    = "save"
	SourceImport  = "import"
	SourceRestore = "restore"
)

// InvalidError lists what is wrong with a design or its name.
type InvalidError struct {
	Message string
	Issues  []design.Issue
}

func (e *InvalidError) Error() string { return e.Message }

// Template is a built-in or saved template with its current design.
type Template struct {
	ID       string
	Name     string
	Builtin  bool
	BasedOn  string // saved only: the built-in it started from
	Version  int
	Archived bool
	Spec     design.Spec
}

// Lookup finds a template by id: a built-in, or a saved template (archived
// ones included, so drafts that use them still render).
func Lookup(ctx context.Context, q *dbq.Queries, id string) (Template, error) {
	if s, ok := design.Builtin(id); ok {
		return Template{ID: s.ID, Name: s.Name, Builtin: true, Version: 1, Spec: s}, nil
	}
	uid, err := uuid.Parse(id)
	if err != nil || uid.String() != id {
		return Template{}, ErrNotFound
	}
	row, err := q.GetTemplateCurrent(ctx, uid)
	if errors.Is(err, pgx.ErrNoRows) {
		return Template{}, ErrNotFound
	}
	if err != nil {
		return Template{}, err
	}
	return fromRow(row.ID, row.Name, row.BasedOn, row.CurrentVersion, row.ArchivedAt != nil, row.Spec)
}

// Exists reports whether id names a built-in or a saved, not archived, template.
func Exists(ctx context.Context, q *dbq.Queries, id string) (bool, error) {
	t, err := Lookup(ctx, q, id)
	if errors.Is(err, ErrNotFound) {
		return false, nil
	}
	return err == nil && !t.Archived, err
}

// List returns the built-in templates, then the saved ones by name.
func List(ctx context.Context, q *dbq.Queries) ([]Template, error) {
	var out []Template
	for _, s := range design.Builtins() {
		out = append(out, Template{ID: s.ID, Name: s.Name, Builtin: true, Version: 1, Spec: s})
	}
	rows, err := q.ListTemplatesCurrent(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		t, err := fromRow(r.ID, r.Name, r.BasedOn, r.CurrentVersion, false, r.Spec)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, nil
}

// Create saves spec as a new template named name.
func Create(ctx context.Context, pool *pgxpool.Pool, name string, spec design.Spec) (Template, error) {
	return create(ctx, pool, name, spec, SourceSave)
}

// Import saves a design read from an exported file as a new template. The
// caller has already checked the file against the spec's JSON schema; the
// design is validated again here like any other save.
func Import(ctx context.Context, pool *pgxpool.Pool, name string, spec design.Spec) (Template, error) {
	return create(ctx, pool, name, spec, SourceImport)
}

func create(ctx context.Context, pool *pgxpool.Pool, name string, spec design.Spec, source string) (Template, error) {
	name, err := checkName(name)
	if err != nil {
		return Template{}, err
	}
	basedOn := ""
	if _, ok := design.Builtin(spec.ID); ok {
		basedOn = spec.ID
	} else if b, err := baseOf(ctx, dbq.New(pool), spec.ID); err == nil {
		basedOn = b
	}
	var out Template
	err = database.InTx(ctx, pool, func(tx pgx.Tx) error {
		q := dbq.New(pool).WithTx(tx)
		t, err := q.CreateTemplate(ctx, dbq.CreateTemplateParams{Name: name, BasedOn: basedOn})
		if err != nil {
			return err
		}
		out, err = saveVersion(ctx, q, t, name, 1, spec, source, nil)
		return err
	})
	return out, err
}

// Save adds a new version of a saved template.
func Save(ctx context.Context, pool *pgxpool.Pool, id string, name string, spec design.Spec) (Template, error) {
	if _, ok := design.Builtin(id); ok {
		return Template{}, ErrBuiltin
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return Template{}, ErrNotFound
	}
	if name, err = checkName(name); err != nil {
		return Template{}, err
	}
	var out Template
	err = database.InTx(ctx, pool, func(tx pgx.Tx) error {
		q := dbq.New(pool).WithTx(tx)
		if _, err := q.GetTemplateForUpdate(ctx, uid); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return err
		}
		t, err := q.BumpTemplateVersion(ctx, dbq.BumpTemplateVersionParams{ID: uid, Name: name})
		if err != nil {
			return err
		}
		out, err = saveVersion(ctx, q, t, name, t.CurrentVersion, spec, SourceSave, nil)
		return err
	})
	return out, err
}

// Archive hides a saved template from lists. Drafts that use it keep rendering
// with it; issued invoices are unaffected because they keep their own copy.
func Archive(ctx context.Context, q *dbq.Queries, id string) error {
	if _, ok := design.Builtin(id); ok {
		return ErrBuiltin
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return ErrNotFound
	}
	n, err := q.ArchiveTemplate(ctx, uid)
	if err == nil && n == 0 {
		return ErrNotFound
	}
	return err
}

// Version is one entry in a saved template's history.
type Version struct {
	Version      int
	Source       string // SourceSave, SourceImport or SourceRestore
	RestoredFrom int    // for SourceRestore: the version it was restored from
	Current      bool
	CreatedAt    time.Time
}

// MaxVersionPage is the most versions Versions returns at once.
const MaxVersionPage = 100

// Versions lists a saved template's versions, newest first. before = 0 starts
// at the newest; otherwise only versions older than before are listed.
func Versions(ctx context.Context, q *dbq.Queries, id string, before, limit int) ([]Version, error) {
	t, err := Lookup(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if t.Builtin {
		return nil, ErrBuiltin
	}
	limit = min(max(limit, 1), MaxVersionPage)
	rows, err := q.ListTemplateVersions(ctx, dbq.ListTemplateVersionsParams{
		TemplateID: uuid.MustParse(t.ID), Before: int32(max(before, 0)), PageSize: int32(limit),
	})
	if err != nil {
		return nil, err
	}
	out := make([]Version, 0, len(rows))
	for _, r := range rows {
		v := Version{Version: int(r.Version), Source: r.Source, Current: int(r.Version) == t.Version, CreatedAt: r.CreatedAt}
		if r.RestoredFrom != nil {
			v.RestoredFrom = int(*r.RestoredFrom)
		}
		out = append(out, v)
	}
	return out, nil
}

// VersionSpec returns the design saved as one version of a template.
func VersionSpec(ctx context.Context, q *dbq.Queries, id string, version int) (design.Spec, error) {
	t, err := Lookup(ctx, q, id)
	if err != nil {
		return design.Spec{}, err
	}
	if t.Builtin {
		return design.Spec{}, ErrBuiltin
	}
	row, err := q.GetTemplateVersion(ctx, dbq.GetTemplateVersionParams{TemplateID: uuid.MustParse(t.ID), Version: int32(version)})
	if errors.Is(err, pgx.ErrNoRows) {
		return design.Spec{}, ErrVersionNotFound
	}
	if err != nil {
		return design.Spec{}, err
	}
	var s design.Spec
	if err := json.Unmarshal(row.Spec, &s); err != nil {
		return design.Spec{}, fmt.Errorf("template %s version %d: %w", t.ID, version, err)
	}
	return s, nil
}

// Restore makes an old version current again by saving its design as a new
// version. History is never rewritten: the versions in between stay.
func Restore(ctx context.Context, pool *pgxpool.Pool, id string, version int) (Template, error) {
	if _, ok := design.Builtin(id); ok {
		return Template{}, ErrBuiltin
	}
	uid, err := uuid.Parse(id)
	if err != nil {
		return Template{}, ErrNotFound
	}
	var out Template
	err = database.InTx(ctx, pool, func(tx pgx.Tx) error {
		q := dbq.New(pool).WithTx(tx)
		cur, err := q.GetTemplateForUpdate(ctx, uid)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		old, err := q.GetTemplateVersion(ctx, dbq.GetTemplateVersionParams{TemplateID: uid, Version: int32(version)})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrVersionNotFound
		}
		if err != nil {
			return err
		}
		if old.Version == cur.CurrentVersion {
			return ErrCurrentVersion
		}
		var spec design.Spec
		if err := json.Unmarshal(old.Spec, &spec); err != nil {
			return fmt.Errorf("template %s version %d: %w", id, version, err)
		}
		t, err := q.BumpTemplateVersion(ctx, dbq.BumpTemplateVersionParams{ID: uid, Name: cur.Name})
		if err != nil {
			return err
		}
		from := old.Version
		out, err = saveVersion(ctx, q, t, cur.Name, t.CurrentVersion, spec, SourceRestore, &from)
		return err
	})
	return out, err
}

func saveVersion(ctx context.Context, q *dbq.Queries, t dbq.Template, name string, version int32, spec design.Spec, source string, restoredFrom *int32) (Template, error) {
	spec.ID = t.ID.String()
	spec.Name = name
	spec.SpecVersion = design.CurrentSpecVersion
	if issues := design.Validate(spec); design.HasErrors(issues) {
		return Template{}, &InvalidError{Message: "The design has problems to fix before it can be saved.", Issues: issues}
	}
	raw, err := json.Marshal(spec)
	if err != nil {
		return Template{}, err
	}
	if err := q.InsertTemplateVersion(ctx, dbq.InsertTemplateVersionParams{
		TemplateID: t.ID, Version: version, Spec: raw, Source: source, RestoredFrom: restoredFrom,
	}); err != nil {
		return Template{}, err
	}
	return Template{ID: spec.ID, Name: name, BasedOn: t.BasedOn, Version: int(version), Spec: spec}, nil
}

func fromRow(id uuid.UUID, name, basedOn string, version int32, archived bool, raw json.RawMessage) (Template, error) {
	var s design.Spec
	if err := json.Unmarshal(raw, &s); err != nil {
		return Template{}, fmt.Errorf("template %s: %w", id, err)
	}
	return Template{ID: id.String(), Name: name, BasedOn: basedOn, Version: int(version), Archived: archived, Spec: s}, nil
}

// baseOf is the built-in a saved template started from, so a copy of a copy
// still remembers its origin.
func baseOf(ctx context.Context, q *dbq.Queries, id string) (string, error) {
	uid, err := uuid.Parse(id)
	if err != nil {
		return "", err
	}
	row, err := q.GetTemplateCurrent(ctx, uid)
	return row.BasedOn, err
}

func checkName(name string) (string, error) {
	name = strings.TrimSpace(name)
	switch {
	case name == "":
		return "", &InvalidError{Message: "Give the design a name."}
	case utf8.RuneCountInString(name) > MaxNameLength:
		return "", &InvalidError{Message: fmt.Sprintf("Use at most %d characters for the name.", MaxNameLength)}
	}
	return name, nil
}
