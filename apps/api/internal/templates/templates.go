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
		out, err = saveVersion(ctx, q, t, name, 1, spec)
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
		out, err = saveVersion(ctx, q, t, name, t.CurrentVersion, spec)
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

func saveVersion(ctx context.Context, q *dbq.Queries, t dbq.Template, name string, version int32, spec design.Spec) (Template, error) {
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
	if err := q.InsertTemplateVersion(ctx, dbq.InsertTemplateVersionParams{TemplateID: t.ID, Version: version, Spec: raw}); err != nil {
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
