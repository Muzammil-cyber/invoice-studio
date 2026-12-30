package httpapi

import (
	"context"
	"errors"
	"invoice-studio/api/internal/templates"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"invoice-studio/api/internal/business"
	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/files"
	"invoice-studio/api/internal/locale"
	"invoice-studio/api/internal/platform/database"
)

type BusinessProfileListOutput struct {
	Body []business.BusinessProfile
}

type BusinessProfileOutput struct {
	Body business.BusinessProfile
}

type BusinessProfileIDInput struct {
	ID uuid.UUID `path:"id" format:"uuid"`
}

type BusinessProfileWriteInput struct {
	Body business.BusinessProfileInput
}

type BusinessProfileUpdateInput struct {
	ID   uuid.UUID `path:"id" format:"uuid"`
	Body business.BusinessProfileInput
}

type LogoUploadForm struct {
	File huma.FormFile `form:"file" required:"true" doc:"A PNG or JPEG image, at most 5 MB and 4000 pixels on each side"`
}

type LogoUploadInput struct {
	ID      uuid.UUID `path:"id" format:"uuid"`
	RawBody huma.MultipartFormFiles[LogoUploadForm]
}

type NumberExampleOutput struct {
	Body struct {
		Valid   bool   `json:"valid"`
		Example string `json:"example,omitempty" doc:"The next invoice number, when the format is valid"`
		Message string `json:"message,omitempty" doc:"What is wrong with the format, when it is not valid"`
	}
}

type CountryListOutput struct {
	Body []business.Country
}

type LocaleListOutput struct {
	Body []locale.Locale
}

type FileOutput struct {
	ContentType        string `header:"Content-Type"`
	ContentDisposition string `header:"Content-Disposition"`
	CacheControl       string `header:"Cache-Control"`
	ETag               string `header:"ETag"`
	NoSniff            string `header:"X-Content-Type-Options"`
	CSP                string `header:"Content-Security-Policy"`
	Body               []byte
}

// registerBusiness registers: Business profiles, logo upload, file downloads.
func registerBusiness(api huma.API, d Deps) {
	tags := []string{"Business"}
	base := "/api/v1/business-profiles"

	huma.Register(api, huma.Operation{
		OperationID: "listBusinessProfiles",
		Method:      http.MethodGet,
		Path:        base,
		Summary:     "List business profiles",
		Description: "The default profile comes first. Archived profiles are left out unless archived=true.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		Archived bool `query:"archived" doc:"Include archived profiles"`
	}) (*BusinessProfileListOutput, error) {
		rows, err := d.Queries.ListBusinessProfiles(ctx, in.Archived)
		if err != nil {
			return nil, err
		}
		out := &BusinessProfileListOutput{Body: make([]business.BusinessProfile, 0, len(rows))}
		for _, r := range rows {
			p, err := business.Load(ctx, d.Queries, r, time.Now())
			if err != nil {
				return nil, err
			}
			out.Body = append(out.Body, p)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "exampleInvoiceNumber",
		Method:      http.MethodGet,
		Path:        base + "/number-example",
		Summary:     "Preview an invoice or estimate number format",
		Description: "Shows the number the next invoice issued (or estimate created) this year would get with the given format and prefix. With a profile id it continues that profile's numbering; otherwise it starts at 1.",
		Tags:        tags,
	}, func(ctx context.Context, in *struct {
		Format    string    `query:"format" maxLength:"60"`
		Prefix    string    `query:"prefix" maxLength:"20"`
		ProfileID uuid.UUID `query:"profileId" format:"uuid" doc:"Continue this profile's numbering"`
		Kind      string    `query:"kind" enum:"invoice,estimate" default:"invoice" doc:"Which sequence to continue"`
	}) (*NumberExampleOutput, error) {
		out := &NumberExampleOutput{}
		format, prefix := strings.TrimSpace(in.Format), strings.TrimSpace(in.Prefix)
		if err := business.ValidateNumberFormat(format); err != nil {
			out.Body.Message = strings.ToUpper(err.Error()[:1]) + err.Error()[1:] + "."
			return out, nil
		}
		if strings.ContainsAny(prefix, "{}") {
			out.Body.Message = "The prefix can't contain { or }."
			return out, nil
		}
		year := time.Now().Year()
		seq := int64(1)
		if in.ProfileID != uuid.Nil {
			p := dbq.BusinessProfile{ID: in.ProfileID, InvoiceNumberFormat: format, EstimateNumberFormat: format}
			next := business.NextSequence
			if in.Kind == "estimate" {
				next = business.NextEstimateSequence
			}
			n, err := next(ctx, d.Queries, p, year)
			if err != nil {
				return nil, err
			}
			seq = n
		}
		out.Body.Valid = true
		out.Body.Example = business.FormatNumber(format, prefix, year, seq)
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getBusinessProfile",
		Method:      http.MethodGet,
		Path:        base + "/{id}",
		Summary:     "Get a business profile",
		Tags:        tags,
	}, func(ctx context.Context, in *BusinessProfileIDInput) (*BusinessProfileOutput, error) {
		p, err := d.Queries.GetBusinessProfile(ctx, in.ID)
		return profileResult(ctx, d.Queries, p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID:   "createBusinessProfile",
		Method:        http.MethodPost,
		Path:          base,
		Summary:       "Create a business profile",
		Description:   "The first profile becomes the default.",
		Tags:          tags,
		DefaultStatus: http.StatusCreated,
	}, func(ctx context.Context, in *BusinessProfileWriteInput) (*BusinessProfileOutput, error) {
		body := in.Body
		if err := checkProfile(ctx, d.Queries, &body); err != nil {
			return nil, err
		}
		p, err := d.Queries.CreateBusinessProfile(ctx, business.CreateParams(body))
		return profileResult(ctx, d.Queries, p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "updateBusinessProfile",
		Method:      http.MethodPut,
		Path:        base + "/{id}",
		Summary:     "Update a business profile",
		Description: "Replaces every editable field. Issued invoices keep the details they were issued with.",
		Tags:        tags,
	}, func(ctx context.Context, in *BusinessProfileUpdateInput) (*BusinessProfileOutput, error) {
		body := in.Body
		if err := checkProfile(ctx, d.Queries, &body); err != nil {
			return nil, err
		}
		p, err := d.Queries.UpdateBusinessProfile(ctx, business.UpdateParams(in.ID, body))
		return profileResult(ctx, d.Queries, p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "archiveBusinessProfile",
		Method:      http.MethodPost,
		Path:        base + "/{id}/archive",
		Summary:     "Archive a business profile",
		Description: "Archived profiles are hidden from pickers. The default profile can't be archived.",
		Tags:        tags,
		Errors:      []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *BusinessProfileIDInput) (*BusinessProfileOutput, error) {
		p, err := d.Queries.ArchiveBusinessProfile(ctx, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			if _, gerr := d.Queries.GetBusinessProfile(ctx, in.ID); gerr == nil {
				return nil, huma.Error409Conflict("This is your default business profile, so it can't be archived. Make another profile the default first.")
			}
		}
		return profileResult(ctx, d.Queries, p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "unarchiveBusinessProfile",
		Method:      http.MethodPost,
		Path:        base + "/{id}/unarchive",
		Summary:     "Restore an archived business profile",
		Tags:        tags,
	}, func(ctx context.Context, in *BusinessProfileIDInput) (*BusinessProfileOutput, error) {
		p, err := d.Queries.UnarchiveBusinessProfile(ctx, in.ID)
		return profileResult(ctx, d.Queries, p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "setDefaultBusinessProfile",
		Method:      http.MethodPost,
		Path:        base + "/{id}/default",
		Summary:     "Make a business profile the default",
		Description: "New invoices and the Design Studio use the default profile.",
		Tags:        tags,
		Errors:      []int{http.StatusNotFound, http.StatusConflict},
	}, func(ctx context.Context, in *BusinessProfileIDInput) (*BusinessProfileOutput, error) {
		var p dbq.BusinessProfile
		err := database.InTx(ctx, d.DB, func(tx pgx.Tx) error {
			q := d.Queries.WithTx(tx)
			cur, err := q.GetBusinessProfile(ctx, in.ID)
			if err != nil {
				return err
			}
			if cur.ArchivedAt != nil {
				return huma.Error409Conflict("This profile is archived. Restore it before making it the default.")
			}
			if err := q.ClearDefaultBusinessProfile(ctx, in.ID); err != nil {
				return err
			}
			p, err = q.SetDefaultBusinessProfile(ctx, in.ID)
			return err
		})
		return profileResult(ctx, d.Queries, p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID:  "uploadBusinessLogo",
		Method:       http.MethodPut,
		Path:         base + "/{id}/logo",
		Summary:      "Upload a business logo",
		Description:  "PNG or JPEG, at most 5 MB and 4000 pixels on each side. Transparent borders are trimmed from PNGs. SVG is not accepted.",
		Tags:         tags,
		MaxBodyBytes: business.MaxLogoBytes + 1<<20, // room for the multipart envelope
		// Spelled out (OpenAPI 3.0 style, format: binary) so generated clients take a Blob.
		RequestBody: &huma.RequestBody{
			Required: true,
			Content: map[string]*huma.MediaType{"multipart/form-data": {
				Schema: &huma.Schema{
					Type:     "object",
					Required: []string{"file"},
					Properties: map[string]*huma.Schema{"file": {
						Type: "string", Format: "binary",
						Description: "A PNG or JPEG image, at most 5 MB and 4000 pixels on each side",
					}},
				},
				Encoding: map[string]*huma.Encoding{"file": {ContentType: "application/octet-stream"}},
			}},
		},
		Errors: []int{http.StatusNotFound, http.StatusRequestEntityTooLarge, http.StatusUnprocessableEntity},
	}, func(ctx context.Context, in *LogoUploadInput) (*BusinessProfileOutput, error) {
		form := in.RawBody.Data()
		if form == nil || !form.File.IsSet {
			return nil, huma.Error422UnprocessableEntity("Choose an image to upload.", &huma.ErrorDetail{Location: "body.file", Message: "Choose an image to upload."})
		}
		if form.File.Size > business.MaxLogoBytes {
			return nil, logoError("The logo is larger than 5 MB. Export a smaller PNG or JPEG and try again.")
		}
		data, err := io.ReadAll(io.LimitReader(form.File, business.MaxLogoBytes+1))
		if err != nil {
			return nil, err
		}
		logo, err := business.PrepareLogo(data)
		if errors.Is(err, business.ErrLogo) {
			return nil, logoError(err.Error())
		}
		if err != nil {
			return nil, err
		}
		if _, err := d.Queries.GetBusinessProfile(ctx, in.ID); err != nil {
			return profileResult(ctx, d.Queries, dbq.BusinessProfile{}, err)
		}
		var p dbq.BusinessProfile
		err = database.InTx(ctx, d.DB, func(tx pgx.Tx) error {
			q := d.Queries.WithTx(tx)
			f, err := files.Save(ctx, q, d.Storage, files.KindLogo, logoFilename(form.File.Filename, logo.Ext), logo.ContentType, logo.Ext, logo.Data)
			if err != nil {
				return err
			}
			p, err = q.SetBusinessProfileLogo(ctx, dbq.SetBusinessProfileLogoParams{ID: in.ID, LogoFileID: &f.ID})
			return err
		})
		return profileResult(ctx, d.Queries, p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "deleteBusinessLogo",
		Method:      http.MethodDelete,
		Path:        base + "/{id}/logo",
		Summary:     "Remove a business logo",
		Description: "Invoices already issued keep the logo they were issued with.",
		Tags:        tags,
	}, func(ctx context.Context, in *BusinessProfileIDInput) (*BusinessProfileOutput, error) {
		p, err := d.Queries.SetBusinessProfileLogo(ctx, dbq.SetBusinessProfileLogoParams{ID: in.ID})
		return profileResult(ctx, d.Queries, p, err)
	})

	huma.Register(api, huma.Operation{
		OperationID: "listLocales",
		Method:      http.MethodGet,
		Path:        "/api/v1/locales",
		Summary:     "Languages for recurring-invoice placeholders",
		Description: "The languages a business profile can use for month names in placeholders such as {month}.",
		Tags:        tags,
	}, func(ctx context.Context, _ *struct{}) (*LocaleListOutput, error) {
		return &LocaleListOutput{Body: locale.List()}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "listCountries",
		Method:      http.MethodGet,
		Path:        "/api/v1/countries",
		Summary:     "Countries that can be printed in addresses",
		Tags:        tags,
	}, func(ctx context.Context, _ *struct{}) (*CountryListOutput, error) {
		return &CountryListOutput{Body: business.Countries()}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "getFile",
		Method:      http.MethodGet,
		Path:        "/api/v1/files/{id}",
		Summary:     "Download a stored file",
		Description: "Logos and invoice PDFs. Files never change, so they can be cached for a long time.",
		Tags:        []string{"Files"},
		Responses: map[string]*huma.Response{
			"200": {Description: "The file", Content: map[string]*huma.MediaType{"application/octet-stream": {}}},
		},
	}, func(ctx context.Context, in *struct {
		ID uuid.UUID `path:"id" format:"uuid"`
	}) (*FileOutput, error) {
		f, data, err := files.Load(ctx, d.Queries, d.Storage, in.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, huma.Error404NotFound("file not found")
		}
		if err != nil {
			return nil, err
		}
		return &FileOutput{
			ContentType:        f.ContentType,
			ContentDisposition: mime.FormatMediaType("inline", map[string]string{"filename": f.Filename}),
			CacheControl:       "private, max-age=31536000, immutable",
			ETag:               `"` + f.Sha256 + `"`,
			NoSniff:            "nosniff",
			CSP:                "default-src 'none'; img-src 'self'; style-src 'unsafe-inline'; sandbox",
			Body:               data,
		}, nil
	})
}

// checkProfile normalizes and validates input, returning a 422 with a
// location per problem.
func checkProfile(ctx context.Context, q *dbq.Queries, in *business.BusinessProfileInput) error {
	business.Normalize(in)
	problems := business.Validate(*in)
	if in.DefaultTemplateID != "" {
		ok, err := templates.Exists(ctx, q, in.DefaultTemplateID)
		if err != nil {
			return err
		}
		if !ok {
			problems = append(problems, business.FieldError{Field: "defaultTemplateId", Message: "Choose a design from the list."})
		}
	}
	if in.ReceivingAccountID != "" {
		id, err := uuid.Parse(in.ReceivingAccountID)
		if err == nil {
			_, err = q.FinanceGetAccount(ctx, id)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			problems = append(problems, business.FieldError{Field: "receivingAccountId", Message: "Choose an account from the list."})
		} else if err != nil {
			return err
		}
	}
	if len(problems) == 0 {
		return nil
	}
	errs := make([]error, len(problems))
	for i, p := range problems {
		errs[i] = &huma.ErrorDetail{Location: "body." + p.Field, Message: p.Message}
	}
	return huma.Error422UnprocessableEntity("Some details need fixing.", errs...)
}

// profileResult turns a query result into a response: 404 when the row is
// missing, the API shape otherwise.
func profileResult(ctx context.Context, q *dbq.Queries, p dbq.BusinessProfile, err error) (*BusinessProfileOutput, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, huma.Error404NotFound("Business profile not found. It may have been removed; reload the list.")
	}
	var se huma.StatusError
	if errors.As(err, &se) {
		return nil, se
	}
	if err != nil {
		return nil, err
	}
	out, err := business.Load(ctx, q, p, time.Now())
	if err != nil {
		return nil, err
	}
	return &BusinessProfileOutput{Body: out}, nil
}

func logoError(msg string) error {
	return huma.Error422UnprocessableEntity(msg, &huma.ErrorDetail{Location: "body.file", Message: msg})
}

// logoFilename keeps a readable, safe version of the uploaded name.
func logoFilename(name, ext string) string {
	base := strings.TrimSuffix(path.Base(strings.ReplaceAll(name, `\`, "/")), path.Ext(name))
	var b strings.Builder
	for _, r := range base {
		if r < 0x20 || r == 0x7f || strings.ContainsRune(`"/\;`, r) {
			continue
		}
		b.WriteRune(r)
	}
	s := strings.TrimSpace(b.String())
	if s == "" || s == "." {
		s = "logo"
	}
	if r := []rune(s); len(r) > 100 {
		s = string(r[:100])
	}
	return s + ext
}
