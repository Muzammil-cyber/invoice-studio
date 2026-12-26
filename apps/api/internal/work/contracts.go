package work

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"invoice-studio/api/internal/db/dbq"
	"invoice-studio/api/internal/files"
)

// ExpiringSoonDays is how close to its end date a contract counts as expiring soon.
const ExpiringSoonDays = 30

// ContractInput creates or replaces a contract.
type ContractInput struct {
	ClientID  string `json:"clientId" format:"uuid"`
	ProjectID string `json:"projectId,omitempty" format:"uuid" doc:"Optional; must belong to the same client"`
	Title     string `json:"title" maxLength:"200" example:"Master services agreement"`
	StartDate string `json:"startDate,omitempty" format:"date"`
	EndDate   string `json:"endDate,omitempty" format:"date" doc:"Leave out for an open-ended contract"`
	Notes     string `json:"notes,omitempty" maxLength:"4000"`
	// Agreed terms as the contract states them. All optional.
	Rate             string `json:"rate,omitempty" doc:"The agreed rate, a decimal string in the contract currency" example:"95.00"`
	RateUnit         string `json:"rateUnit,omitempty" enum:"hour,day,week,month,project,item" doc:"What the rate is per"`
	Currency         string `json:"currency,omitempty" maxLength:"3" doc:"ISO code of the rate"`
	PaymentTerms     *int   `json:"paymentTerms,omitempty" minimum:"0" maximum:"365" doc:"Days to pay after the invoice date"`
	BillingFrequency string `json:"billingFrequency,omitempty" enum:"weekly,biweekly,monthly,quarterly,milestone,one_off"`
}

// Contract is an agreement with a client, with its signed files.
type Contract struct {
	ID          string  `json:"id" format:"uuid"`
	ClientID    string  `json:"clientId" format:"uuid"`
	ClientName  string  `json:"clientName"`
	ProjectID   *string `json:"projectId" nullable:"true" format:"uuid"`
	ProjectName *string `json:"projectName" nullable:"true"`
	Title       string  `json:"title"`
	StartDate   *string `json:"startDate" nullable:"true" format:"date"`
	EndDate     *string `json:"endDate" nullable:"true" format:"date"`
	Notes       string  `json:"notes"`
	// Rate is null when the contract states none.
	Rate             *string          `json:"rate" nullable:"true" example:"95.00"`
	RateUnit         string           `json:"rateUnit" doc:"hour, day, week, month, project, item, or empty"`
	Currency         *string          `json:"currency" nullable:"true"`
	PaymentTerms     *int             `json:"paymentTerms" nullable:"true" doc:"Days to pay after the invoice date"`
	BillingFrequency string           `json:"billingFrequency" doc:"weekly, biweekly, monthly, quarterly, milestone, one_off, or empty"`
	State            string           `json:"state" enum:"upcoming,active,expiring,ended,archived" doc:"expiring = ends within 30 days"`
	DaysLeft         *int             `json:"daysLeft" nullable:"true" doc:"Days until the end date, when it is today or later"`
	Files            []WorkAttachment `json:"files"`
	ArchivedAt       *time.Time       `json:"archivedAt" nullable:"true"`
	CreatedAt        time.Time        `json:"createdAt"`
	UpdatedAt        time.Time        `json:"updatedAt"`
}

// ContractListFilter narrows the contract list.
type ContractListFilter struct {
	ClientID  string `query:"client" format:"uuid"`
	ProjectID string `query:"project" format:"uuid"`
	Expiring  bool   `query:"expiring" doc:"Only contracts ending within 30 days"`
	Archived  bool   `query:"archived" doc:"Include archived contracts"`
	Search    string `query:"q" maxLength:"100"`
	Cursor    string `query:"cursor"`
	Limit     int    `query:"limit" minimum:"1" maximum:"200" default:"50"`
}

// ContractListResult is a page of contracts, newest first.
type ContractListResult struct {
	Items      []Contract `json:"items"`
	NextCursor *string    `json:"nextCursor" nullable:"true"`
}

type contractFields struct {
	clientID   uuid.UUID
	projectID  *uuid.UUID
	title      string
	start, end *time.Time
	notes      string
	rate       contractRate
	terms      termFields
}

func checkContract(ctx context.Context, q *dbq.Queries, in ContractInput) (contractFields, error) {
	var fe fieldErrors
	var f contractFields
	c, ok, err := activeClient(ctx, q, &fe, "body.clientId", in.ClientID)
	if err != nil {
		return f, err
	}
	if ok {
		f.clientID = c.ID
	}
	if pid := parseOptionalID(&fe, "body.projectId", in.ProjectID); pid != nil {
		p, err := q.ProjectGet(ctx, *pid)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			fe.add("body.projectId", "no project has this id")
		case err != nil:
			return f, err
		case ok && p.ClientID != c.ID:
			fe.add("body.projectId", "this project belongs to %s; pick one of this client's projects", p.ClientName)
		default:
			f.projectID = pid
		}
	}
	f.title = strings.TrimSpace(in.Title)
	if f.title == "" {
		fe.add("body.title", "give the contract a title")
	}
	f.start = parseOptionalDate(&fe, "body.startDate", in.StartDate)
	f.end = parseOptionalDate(&fe, "body.endDate", in.EndDate)
	if f.start != nil && f.end != nil && f.end.Before(*f.start) {
		fe.add("body.endDate", "the end date can't be before the start date")
	}
	f.notes = strings.TrimSpace(in.Notes)
	f.rate = checkContractRate(&fe, in.Rate, in.RateUnit, in.Currency)
	f.terms = checkTerms(&fe, in.PaymentTerms, in.BillingFrequency, "", "")
	return f, fe.err("the contract has problems")
}

// CreateContract saves a new contract (files are attached separately).
func (s *Service) CreateContract(ctx context.Context, in ContractInput) (Contract, error) {
	var id uuid.UUID
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		f, err := checkContract(ctx, q, in)
		if err != nil {
			return err
		}
		c, err := q.ContractCreate(ctx, dbq.ContractCreateParams{
			ClientID: f.clientID, ProjectID: f.projectID, Title: f.title, StartDate: f.start, EndDate: f.end, Notes: f.notes,
			Rate: f.rate.rate, RateUnit: f.rate.unit, Currency: f.rate.currency,
			PaymentTerms: f.terms.paymentTerms, BillingFrequency: f.terms.frequency,
		})
		if err != nil {
			return err
		}
		id = c.ID
		return audit(ctx, q, "contract.created", "contract", c.ID, map[string]any{"title": f.title})
	})
	if err != nil {
		return Contract{}, err
	}
	return s.GetContract(ctx, id)
}

// UpdateContract replaces a contract's details.
func (s *Service) UpdateContract(ctx context.Context, id uuid.UUID, in ContractInput) (Contract, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		f, err := checkContract(ctx, q, in)
		if err != nil {
			return err
		}
		if _, err := q.ContractUpdate(ctx, dbq.ContractUpdateParams{
			ID: id, ClientID: f.clientID, ProjectID: f.projectID, Title: f.title, StartDate: f.start, EndDate: f.end, Notes: f.notes,
			Rate: f.rate.rate, RateUnit: f.rate.unit, Currency: f.rate.currency,
			PaymentTerms: f.terms.paymentTerms, BillingFrequency: f.terms.frequency,
		}); err != nil {
			return notFound("contract", err)
		}
		return audit(ctx, q, "contract.updated", "contract", id, map[string]any{"title": f.title})
	})
	if err != nil {
		return Contract{}, err
	}
	return s.GetContract(ctx, id)
}

// SetContractArchived archives or restores a contract.
func (s *Service) SetContractArchived(ctx context.Context, id uuid.UUID, archived bool) (Contract, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		if _, err := q.ContractSetArchived(ctx, dbq.ContractSetArchivedParams{ID: id, Archived: archived}); err != nil {
			return notFound("contract", err)
		}
		action := "contract.restored"
		if archived {
			action = "contract.archived"
		}
		return audit(ctx, q, action, "contract", id, nil)
	})
	if err != nil {
		return Contract{}, err
	}
	return s.GetContract(ctx, id)
}

// GetContract returns a contract with its files.
func (s *Service) GetContract(ctx context.Context, id uuid.UUID) (Contract, error) {
	q := dbq.New(s.pool)
	c, err := q.ContractGet(ctx, id)
	if err != nil {
		return Contract{}, notFound("contract", err)
	}
	fs, err := q.ContractFiles(ctx, []uuid.UUID{id})
	if err != nil {
		return Contract{}, err
	}
	out := s.contractToAPI(dbq.Contract{
		ID: c.ID, ClientID: c.ClientID, ProjectID: c.ProjectID, Title: c.Title, StartDate: c.StartDate, EndDate: c.EndDate,
		Notes: c.Notes, ArchivedAt: c.ArchivedAt, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		Rate: c.Rate, RateUnit: c.RateUnit, Currency: c.Currency, PaymentTerms: c.PaymentTerms, BillingFrequency: c.BillingFrequency,
	}, c.ClientName, c.ProjectName)
	for _, f := range fs {
		out.Files = append(out.Files, attachmentToAPI(f.ID, f.Filename, f.ContentType, f.SizeBytes, f.CreatedAt))
	}
	return out, nil
}

func (s *Service) contractToAPI(c dbq.Contract, clientName string, projectName *string) Contract {
	out := Contract{
		ID: c.ID.String(), ClientID: c.ClientID.String(), ClientName: clientName, ProjectID: idString(c.ProjectID),
		ProjectName: projectName, Title: c.Title, StartDate: dateString(c.StartDate), EndDate: dateString(c.EndDate),
		Notes: c.Notes, Files: []WorkAttachment{}, ArchivedAt: c.ArchivedAt, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		RateUnit: c.RateUnit, Currency: c.Currency, BillingFrequency: c.BillingFrequency,
	}
	if c.Rate != nil {
		minor := int32(2)
		if c.Currency != nil {
			minor = mustCurrency(*c.Currency).MinorUnits
		}
		v := rateString(*c.Rate, minor)
		out.Rate = &v
	}
	if c.PaymentTerms != nil {
		n := int(*c.PaymentTerms)
		out.PaymentTerms = &n
	}
	out.State, out.DaysLeft = contractState(c, s.today())
	return out
}

// contractState works out where a contract is in its life on a given day.
func contractState(c dbq.Contract, today time.Time) (string, *int) {
	var left *int
	if c.EndDate != nil && !c.EndDate.Before(today) {
		n := int(c.EndDate.Sub(today).Hours() / 24)
		left = &n
	}
	switch {
	case c.ArchivedAt != nil:
		return "archived", left
	case c.EndDate != nil && c.EndDate.Before(today):
		return "ended", nil
	case c.StartDate != nil && c.StartDate.After(today):
		return "upcoming", left
	case left != nil && *left <= ExpiringSoonDays:
		return "expiring", left
	default:
		return "active", left
	}
}

// ListContracts returns a page of contracts, newest first.
func (s *Service) ListContracts(ctx context.Context, f ContractListFilter) (ContractListResult, error) {
	var fe fieldErrors
	today := s.today()
	p := dbq.ContractListParams{IncludeArchived: f.Archived, Today: today, Q: likePattern(f.Search)}
	p.ClientID = parseOptionalID(&fe, "query.client", f.ClientID)
	p.ProjectID = parseOptionalID(&fe, "query.project", f.ProjectID)
	if f.Expiring {
		until := today.AddDate(0, 0, ExpiringSoonDays)
		p.ExpiringBefore = &until
	}
	if f.Cursor != "" {
		p.AfterAt, p.AfterID = cursorTimeID(&fe, f.Cursor)
		p.HasCursor = true
	}
	if err := fe.err("the filter has problems"); err != nil {
		return ContractListResult{}, err
	}
	limit := pageLimit(f.Limit)
	p.Lim = int32(limit + 1)
	q := dbq.New(s.pool)
	rows, err := q.ContractList(ctx, p)
	if err != nil {
		return ContractListResult{}, err
	}
	out := ContractListResult{Items: []Contract{}}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		c := timeCursor(last.CreatedAt, last.ID)
		out.NextCursor = &c
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	fs, err := q.ContractFiles(ctx, ids)
	if err != nil {
		return ContractListResult{}, err
	}
	byContract := map[uuid.UUID][]WorkAttachment{}
	for _, f := range fs {
		byContract[f.ContractID] = append(byContract[f.ContractID], attachmentToAPI(f.ID, f.Filename, f.ContentType, f.SizeBytes, f.CreatedAt))
	}
	for _, r := range rows {
		c := s.contractToAPI(dbq.Contract{
			ID: r.ID, ClientID: r.ClientID, ProjectID: r.ProjectID, Title: r.Title, StartDate: r.StartDate, EndDate: r.EndDate,
			Notes: r.Notes, ArchivedAt: r.ArchivedAt, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			Rate: r.Rate, RateUnit: r.RateUnit, Currency: r.Currency, PaymentTerms: r.PaymentTerms, BillingFrequency: r.BillingFrequency,
		}, r.ClientName, r.ProjectName)
		if a := byContract[r.ID]; a != nil {
			c.Files = a
		}
		out.Items = append(out.Items, c)
	}
	return out, nil
}

// AttachContractFile stores a checked upload and attaches it to a contract.
func (s *Service) AttachContractFile(ctx context.Context, id uuid.UUID, a Attachment) (Contract, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		c, err := q.ContractGet(ctx, id)
		if err != nil {
			return notFound("contract", err)
		}
		if c.ArchivedAt != nil {
			return conflict("this contract is archived; restore it before adding files")
		}
		existing, err := q.ContractFiles(ctx, []uuid.UUID{id})
		if err != nil {
			return err
		}
		if len(existing) >= MaxAttachments {
			return conflict("a contract can hold %d files; remove one before adding another", MaxAttachments)
		}
		f, err := files.Save(ctx, q, s.store, KindAttachment, a.Filename, a.ContentType, a.Ext, a.Data)
		if err != nil {
			return err
		}
		if err := q.ContractAddFile(ctx, dbq.ContractAddFileParams{ContractID: id, FileID: f.ID}); err != nil {
			return err
		}
		return audit(ctx, q, "contract.file_added", "contract", id, map[string]any{"fileId": f.ID.String(), "filename": a.Filename})
	})
	if err != nil {
		return Contract{}, err
	}
	return s.GetContract(ctx, id)
}

// RemoveContractFile detaches a file from a contract. The stored file is kept.
func (s *Service) RemoveContractFile(ctx context.Context, id, fileID uuid.UUID) (Contract, error) {
	err := s.tx(ctx, func(_ pgx.Tx, q *dbq.Queries) error {
		n, err := q.ContractRemoveFile(ctx, dbq.ContractRemoveFileParams{ContractID: id, FileID: fileID})
		if err != nil {
			return err
		}
		if n == 0 {
			return &NotFoundError{What: "contract file"}
		}
		return audit(ctx, q, "contract.file_removed", "contract", id, map[string]any{"fileId": fileID.String()})
	})
	if err != nil {
		return Contract{}, err
	}
	return s.GetContract(ctx, id)
}
