package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"invoice-studio/api/internal/design"
	"invoice-studio/api/internal/templates"
)

// MaxDesignFileBytes caps an imported design file. Real designs are a few KB;
// the limit keeps a mistaken upload from being parsed at all.
const MaxDesignFileBytes = 256 << 10

type TemplateImportInput struct {
	Body struct {
		Name    string `json:"name,omitempty" maxLength:"80" doc:"Name for the new template; defaults to the name in the file"`
		Content string `json:"content" minLength:"1" doc:"The exported design file (JSON text), at most 256 KB. Requests are capped at 1 MB."`
	}
}

type TemplateVersionSummary struct {
	Version      int       `json:"version"`
	Source       string    `json:"source" enum:"save,import,restore" doc:"How the version was made"`
	RestoredFrom int       `json:"restoredFrom,omitempty" doc:"For restored versions: the version it was restored from"`
	Current      bool      `json:"current" doc:"Whether this is the template's current version"`
	CreatedAt    time.Time `json:"createdAt"`
}

type TemplateVersionListOutput struct {
	Body struct {
		Items      []TemplateVersionSummary `json:"items"`
		NextCursor string                   `json:"nextCursor,omitempty" doc:"Pass as cursor to get the next page; absent on the last page"`
	}
}

type templateVersionPath struct {
	ID      string `path:"id"`
	Version int    `path:"version" minimum:"1"`
}

// registerDesignHistory adds design file import and saved-template version
// history. Export needs no endpoint: the design studio downloads the spec it
// already holds, which is exactly what import accepts.
func registerDesignHistory(api huma.API, d Deps) {
	tags := []string{"Design"}
	specSchema := api.OpenAPI().Components.Schemas.Schema(reflect.TypeFor[design.Spec](), true, "")

	huma.Register(api, huma.Operation{
		OperationID:   "importTemplate",
		Method:        http.MethodPost,
		Path:          "/api/v1/design/templates/import",
		Summary:       "Import a design file as a new template",
		Description:   "Accepts a file made by exporting a design. It must use a spec version this app reads, match the design schema and pass the design checks. Designs are data only: nothing in the file is run.",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
		Errors:        []int{http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *TemplateImportInput) (*TemplateSummaryOutput, error) {
		spec, err := parseDesignFile(api.OpenAPI().Components.Schemas, specSchema, in.Body.Content)
		if err != nil {
			return nil, err
		}
		name := strings.TrimSpace(in.Body.Name)
		if name == "" {
			name = strings.TrimSpace(spec.Name)
		}
		if name == "" {
			name = "Imported design"
		}
		t, err := templates.Import(ctx, d.DB, name, spec)
		if err != nil {
			return nil, importError(err)
		}
		_ = audit(ctx, d.Queries, "template.imported", "template", uuid.MustParse(t.ID), map[string]any{"name": t.Name, "basedOn": t.BasedOn})
		return &TemplateSummaryOutput{Body: templateSummary(t)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listTemplateVersions",
		Method:      http.MethodGet,
		Path:        "/api/v1/design/templates/{id}/versions",
		Summary:     "List a saved template's versions, newest first",
		Tags:        tags,
		Errors:      []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *struct {
		ID     string `path:"id"`
		Cursor string `query:"cursor" doc:"nextCursor from the previous page"`
		Limit  int    `query:"limit" minimum:"1" maximum:"100" default:"50"`
	}) (*TemplateVersionListOutput, error) {
		before := 0
		if in.Cursor != "" {
			n, err := strconv.Atoi(in.Cursor)
			if err != nil || n < 1 {
				return nil, huma.Error400BadRequest("The page cursor is not valid. Reload the list and try again.")
			}
			before = n
		}
		limit := in.Limit
		if limit == 0 {
			limit = 50
		}
		// Ask for one extra to know whether there is another page.
		list, err := templates.Versions(ctx, d.Queries, in.ID, before, limit+1)
		if err != nil {
			return nil, versionError(err)
		}
		out := &TemplateVersionListOutput{}
		out.Body.Items = []TemplateVersionSummary{}
		for i, v := range list {
			if i == limit {
				out.Body.NextCursor = strconv.Itoa(list[i-1].Version)
				break
			}
			out.Body.Items = append(out.Body.Items, TemplateVersionSummary{
				Version: v.Version, Source: v.Source, RestoredFrom: v.RestoredFrom, Current: v.Current, CreatedAt: v.CreatedAt,
			})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getTemplateVersion",
		Method:      http.MethodGet,
		Path:        "/api/v1/design/templates/{id}/versions/{version}",
		Summary:     "Get the design saved as one version of a template",
		Tags:        tags,
		Errors:      []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *templateVersionPath) (*TemplateOutput, error) {
		spec, err := templates.VersionSpec(ctx, d.Queries, in.ID, in.Version)
		if err != nil {
			return nil, versionError(err)
		}
		return &TemplateOutput{Body: spec}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "restoreTemplateVersion",
		Method:      http.MethodPost,
		Path:        "/api/v1/design/templates/{id}/versions/{version}/restore",
		Summary:     "Make an old version current again",
		Description: "Saves the old version's design as a new version. The versions in between are kept.",
		Tags:        tags,
		Errors:      []int{http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *templateVersionPath) (*TemplateSummaryOutput, error) {
		t, err := templates.Restore(ctx, d.DB, in.ID, in.Version)
		if err != nil {
			return nil, versionError(err)
		}
		_ = audit(ctx, d.Queries, "template.restored", "template", uuid.MustParse(t.ID), map[string]any{"version": t.Version, "restoredFrom": in.Version})
		return &TemplateSummaryOutput{Body: templateSummary(t)}, nil
	})
}

func versionError(err error) error {
	switch {
	case errors.Is(err, templates.ErrVersionNotFound):
		return huma.Error404NotFound("That version doesn't exist. Reload the version list and pick another.")
	case errors.Is(err, templates.ErrCurrentVersion):
		return huma.Error409Conflict("That version is already the current design, so there is nothing to restore.")
	case errors.Is(err, templates.ErrBuiltin):
		return huma.Error409Conflict("Built-in templates have no version history. Save your changes as a new template to start one.")
	}
	return templateError(err)
}

// importError reports design problems against the uploaded file.
func importError(err error) error {
	var inv *templates.InvalidError
	if errors.As(err, &inv) && len(inv.Issues) > 0 {
		errs := []error{}
		for _, is := range inv.Issues {
			if is.Severity == design.SeverityError {
				errs = append(errs, &huma.ErrorDetail{Location: "body.content." + is.Path, Message: is.Path + ": " + is.Message})
			}
		}
		return huma.Error422UnprocessableEntity("The design in this file has problems, so it wasn't imported.", errs...)
	}
	return templateError(err)
}

// parseDesignFile reads an exported design: plain JSON, a spec version this
// build reads, the spec's JSON schema (types, ranges, enums, no unknown
// fields), then a strict decode. Semantic checks (design.Validate) run when
// the template is saved.
func parseDesignFile(reg huma.Registry, schema *huma.Schema, content string) (design.Spec, error) {
	fail := func(msg string, details ...error) error {
		if len(details) == 0 {
			details = []error{&huma.ErrorDetail{Location: "body.content", Message: msg}}
		}
		return huma.Error422UnprocessableEntity(msg, details...)
	}
	raw := []byte(content)
	if len(raw) > MaxDesignFileBytes {
		return design.Spec{}, fail(fmt.Sprintf("The file is %d KB; design files can be at most 256 KB. Export the design again from Invoice Studio.", len(raw)>>10))
	}

	var doc any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			line := 1 + bytes.Count(raw[:min(int(se.Offset), len(raw))], []byte("\n"))
			return design.Spec{}, fail(fmt.Sprintf("The file isn't valid JSON (problem on line %d). Pick a design file exported from Invoice Studio.", line))
		}
		return design.Spec{}, fail("The file isn't valid JSON. Pick a design file exported from Invoice Studio.")
	}
	if dec.More() {
		return design.Spec{}, fail("The file has extra content after the design. Pick a design file exported from Invoice Studio.")
	}
	obj, ok := doc.(map[string]any)
	if !ok {
		return design.Spec{}, fail("The file doesn't contain a design. Pick a design file exported from Invoice Studio.")
	}
	sv, ok := obj["specVersion"]
	if !ok {
		return design.Spec{}, fail("The file has no specVersion, so it isn't an Invoice Studio design. Pick a design file exported from Invoice Studio.")
	}
	if n, ok := sv.(json.Number); !ok || n.String() != strconv.Itoa(design.CurrentSpecVersion) {
		return design.Spec{}, fail(fmt.Sprintf("The file uses design spec version %v; this version of Invoice Studio reads version %d. Export it again from an up-to-date Invoice Studio.", sv, design.CurrentSpecVersion))
	}

	// Huma validates against plain JSON values (float64 numbers).
	var plain any
	_ = json.Unmarshal(raw, &plain)
	res := &huma.ValidateResult{}
	huma.Validate(reg, schema, huma.NewPathBuffer([]byte{}, 0), huma.ModeWriteToServer, plain, res)
	if len(res.Errors) > 0 {
		details := make([]error, 0, len(res.Errors))
		for _, e := range res.Errors {
			var ed *huma.ErrorDetail
			if errors.As(e, &ed) {
				where := ed.Location
				loc := "body.content"
				if where != "" {
					loc += "." + where
				} else {
					where = "design"
				}
				details = append(details, &huma.ErrorDetail{Location: loc, Message: where + ": " + ed.Message, Value: ed.Value})
				continue
			}
			details = append(details, &huma.ErrorDetail{Location: "body.content", Message: e.Error()})
		}
		return design.Spec{}, fail("The file doesn't match the design format, so it wasn't imported.", details...)
	}

	var spec design.Spec
	strict := json.NewDecoder(bytes.NewReader(raw))
	strict.DisallowUnknownFields()
	if err := strict.Decode(&spec); err != nil {
		return design.Spec{}, fail("The file doesn't match the design format: " + err.Error())
	}
	return spec, nil
}
