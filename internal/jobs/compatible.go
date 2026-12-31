package jobs

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/employees"
	"github.com/occupysaas/serenehr/internal/fields"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

// numbers are the ids of the statuses. The description has none, so these are ours.
var numbers = map[string]int{draft: 1, open: 2, onHold: 3, filled: 4, canceled: 5, deleted: 6}

// questions are what applicants can be asked, by the names of BambooHR's API.
var questions = map[string]string{
	"applicationQuestionResume": "resume", "applicationQuestionAddress": "address", "applicationQuestionLinkedinUrl": "linkedinUrl", "applicationQuestionDateAvailable": "dateAvailable",
	"applicationQuestionDesiredSalary": "desiredSalary", "applicationQuestionCoverLetter": "coverLetter", "applicationQuestionReferredBy": "referredBy", "applicationQuestionWebsiteUrl": "websiteUrl",
	"applicationQuestionHighestEducation": "highestEducation", "applicationQuestionCollege": "college", "applicationQuestionReferences": "references",
}

func (s *Service) hiringLeads(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !manages(v) {
		return errForbidden
	}
	records, err := employees.LoadAll(r.Context(), s.DB, v.Today, []*fields.Field{fields.Find("displayName"), fields.Find("status")}, nil)
	if err != nil {
		return err
	}
	type lead struct {
		ID   int64  `json:"employeeId"`
		Name string `json:"preferredFullName"`
	}
	all := []lead{}
	for _, e := range records {
		if value(e.Values["status"]) == "Active" {
			all = append(all, lead{e.ID, value(e.Values["displayName"])})
		}
	}
	slices.SortStableFunc(all, func(a, b lead) int { return cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	httpapi.JSON(w, http.StatusOK, all)
	return nil
}

func value(text *string) string {
	if text == nil {
		return ""
	}
	return *text
}

func (s *Service) locations(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !manages(v) {
		return errForbidden
	}
	rows, err := s.DB.Query(r.Context(), "SELECT id::text, name FROM list_options WHERE list = 'location' AND NOT archived ORDER BY lower(name), id")
	if err != nil {
		return err
	}
	// Our locations are only names.
	type state struct {
		ID   *string `json:"id"`
		Name *string `json:"name"`
		Abbr *string `json:"abbrev"`
		ISO  *string `json:"iso_code"`
	}
	type country struct {
		ID   *string `json:"id"`
		Name *string `json:"name"`
		ISO  *string `json:"iso_code"`
	}
	type location struct {
		ID          string  `json:"id"`
		Name        string  `json:"name"`
		Description *string `json:"description"`
		City        *string `json:"city"`
		State       state   `json:"state"`
		Country     country `json:"country"`
		Zip         *string `json:"zipcode"`
		Address1    *string `json:"addressLine1"`
		Address2    *string `json:"addressLine2"`
		Phone       *string `json:"phone"`
	}
	all, err := pgx.AppendRows([]location{}, rows, func(row pgx.CollectableRow) (l location, err error) { return l, row.Scan(&l.ID, &l.Name) })
	if err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, all)
	return nil
}

// theirs are the names of our fields in BambooHR's form.
var theirs = map[string]string{"title": "postingTitle", "status": "jobStatus", "lead": "hiringLead", "experience": "minimumExperience", "location": "jobLocation", "place": "locationType", "description": "jobDescription"}

func unprocessable(wrong problems) error {
	return &httpapi.Error{Status: http.StatusUnprocessableEntity, Message: "Some fields need another value.", Fields: wrong}
}

// readForm reads the form of create-job-opening.
func readForm(w http.ResponseWriter, r *http.Request) (map[string]string, error) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if form, err := httpapi.IsForm(r); err != nil || !form {
		return nil, httpapi.Fail(http.StatusBadRequest, "The request body must be a form (multipart/form-data).")
	}
	if err := r.ParseMultipartForm(1 << 20); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return nil, httpapi.Fail(http.StatusRequestEntityTooLarge, "The request body is too large.")
		}
		return nil, httpapi.Fail(http.StatusBadRequest, "The form can't be read.")
	}
	sent := map[string]string{}
	wrong := problems{}
	for name, values := range r.MultipartForm.Value {
		sent[name] = values[0]
		if len(values) > 1 {
			wrong[name] = "It is there more than once."
		}
	}
	for name := range r.MultipartForm.File {
		wrong[name] = "Files aren't supported here."
	}
	if len(wrong) > 0 {
		return nil, unprocessable(wrong)
	}
	return sent, nil
}

func (s *Service) createFromForm(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !manages(v) {
		return errForbidden
	}
	sent, err := readForm(w, r)
	if err != nil {
		return err
	}
	wrong := problems{}
	take := func(name string) *string {
		value, ok := sent[name]
		delete(sent, name)
		if !ok {
			return nil
		}
		return &value
	}
	in := input{Title: take("postingTitle"), Lead: take("hiringLead"), Department: take("department"), Employment: take("employmentType"), Experience: take("minimumExperience"),
		Compensation: take("compensation"), Description: take("jobDescription"), Code: take("internalJobCode")}
	status, town, kind := take("jobStatus"), take("jobLocation"), take("locationType")
	o := &opening{place: 1, chosen: strings.TrimSpace(value(status)), team: []int64{}}
	if !slices.Contains(statuses, o.chosen) {
		wrong["jobStatus"] = "It must be one of: " + strings.Join(statuses, ", ") + "."
	}
	if in.Lead == nil {
		wrong["hiringLead"] = "It is missing."
	}
	if in.Description != nil {
		text := plain(*in.Description)
		in.Description = &text
	}
	if strings.TrimSpace(value(in.Description)) == "" {
		wrong["jobDescription"] = "It is missing."
	}
	if in.Experience != nil {
		// The description has this level with an apostrophe too many, and so do programs.
		level := strings.TrimSuffix(strings.TrimSpace(*in.Experience), "'")
		in.Experience = &level
	}
	if value(town) != "" {
		o.place = 0
	}
	if value(kind) != "" {
		if o.place = slices.Index([]string{"0", "1", "2"}, *kind); o.place < 0 {
			o.place = 0
			wrong["locationType"] = "It must be 0, 1 or 2."
		}
	}
	asked := map[string]string{}
	for name, ours := range questions {
		switch answer := strings.ToLower(value(take(name))); answer {
		case "", "false":
		case "true":
			asked[ours] = "true"
		case "required":
			asked[ours] = "Required"
		default:
			wrong[name] = "It must be true, false or Required."
		}
	}
	for name := range sent {
		wrong[name] = "This field isn't supported here."
	}
	ctx := r.Context()
	if err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		if value(town) != "" {
			id, _ := httpapi.ParseID(*town)
			var name string
			err := tx.QueryRow(ctx, "SELECT name FROM list_options WHERE id = $1 AND list = 'location' AND NOT archived", id).Scan(&name)
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if err != nil {
				wrong["jobLocation"] = "There is no location with this id."
			}
			in.Location = &name
		}
		more, err := in.apply(ctx, tx, o, v.Today)
		if err != nil {
			return err
		}
		for name, what := range more {
			if theirs[name] != "" {
				name = theirs[name]
			}
			if wrong[name] == "" {
				wrong[name] = what
			}
		}
		if len(wrong) > 0 {
			return unprocessable(wrong)
		}
		return add(ctx, tx, v, o, asked)
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, map[string]string{"result": "success", "jobOpeningId": text(o.id)})
	return nil
}

type labeled struct {
	ID    *int64 `json:"id"`
	Label string `json:"label"`
}

type summary struct {
	ID       int64     `json:"id"`
	Title    labeled   `json:"title"`
	Posted   *string   `json:"postedDate,omitempty"`
	Location *location `json:"location"`
	Dept     *labeled  `json:"department"`
	Status   struct {
		ID    int    `json:"id"`
		Label string `json:"label"`
	} `json:"status"`
	Lead *leader `json:"hiringLead"`
	// Applicants come with H2.
	New    int     `json:"newApplicantsCount"`
	Active int     `json:"activeApplicantsCount"`
	Total  int     `json:"totalApplicantsCount"`
	URL    *string `json:"postingUrl"`
}

type location struct {
	labeled
	Address struct{} `json:"address"`
}

type leader struct {
	ID       int64    `json:"employeeId"`
	First    string   `json:"firstName"`
	Last     string   `json:"lastName"`
	Avatar   *string  `json:"avatar"`
	JobTitle *labeled `json:"jobTitle"`
}

// groups are the filters by status. All leaves out deleted ones, which have to be asked for.
var groups = map[string][]string{"ALL": statuses, "DRAFT_AND_OPEN": {draft, open}}

// orders are what the list can be sorted by. Nobody has applied yet, so count is the same for all.
var orders = map[string]string{"count": "0::integer", "title": "lower(j.title)", "lead": "(SELECT lower(coalesce(e.preferred_name, e.first_name) || ' ' || e.last_name) FROM employees e WHERE e.id = j.lead_id)",
	"created": "j.created_at", "status": "array_position('{Draft,Open,On Hold,Filled,Canceled,Deleted}'::text[], " + statusNow + ")"}

func (s *Service) summaries(w http.ResponseWriter, r *http.Request, v *access.Viewer) error {
	if !manages(v) {
		return errForbidden
	}
	ctx := r.Context()
	q := httpapi.ReadQuery(r)
	wanted := statuses
	if text := q.Text("statusGroups"); text != "" {
		wanted = []string{}
		for one := range strings.SplitSeq(text, ",") {
			one = strings.TrimSpace(one)
			switch {
			case groups[one] != nil:
				wanted = append(wanted, groups[one]...)
			case numbers[one] != 0:
				wanted = append(wanted, one)
			default:
				q.Wrong("statusGroups", "Each must be one of: ALL, DRAFT_AND_OPEN, "+strings.Join(statuses, ", ")+", Deleted.")
			}
		}
	}
	if text := q.Text("status_ids"); text != "" {
		ids := []int{}
		for one := range strings.SplitSeq(text, ",") {
			id, err := strconv.Atoi(strings.TrimSpace(one))
			if err != nil {
				q.Wrong("status_ids", "It must be ids with commas between them.")
			}
			ids = append(ids, id)
		}
		if !q.Has("statusGroups") {
			wanted = append(slices.Clone(statuses), deleted)
		}
		wanted = slices.DeleteFunc(slices.Clone(wanted), func(name string) bool { return !slices.Contains(ids, numbers[name]) })
	}
	by, direction := q.OneOf("sortBy", "count", "title", "lead", "created", "status"), q.OneOf("sortOrder", "ASC", "DESC")
	if err := q.Err(); err != nil {
		return err
	}
	order := "j.id DESC"
	if by != "" {
		order = orders[by] + " " + direction + ", j.id DESC"
	} else if direction != "" {
		order = "j.id " + direction
	}
	all, err := loadList(ctx, s.DB, "WHERE "+statusNow+" = ANY ($2) ORDER BY "+order, v.Today, wanted)
	if err != nil {
		return err
	}
	set, err := readSettings(ctx, s.DB)
	if err != nil {
		return err
	}
	leads, err := s.leaders(r, v, all)
	if err != nil {
		return err
	}
	answer := []summary{}
	for _, o := range all {
		one := summary{ID: o.id, Title: labeled{Label: o.title}}
		one.Status.ID, one.Status.Label = numbers[o.status], o.status
		if o.postedAt != nil {
			at := o.postedAt.UTC().Format(time.RFC3339)
			one.Posted = &at
		}
		if o.locationID != nil {
			one.Location = &location{labeled: labeled{o.locationID, value(o.location)}}
		}
		if o.departmentID != nil {
			one.Dept = &labeled{o.departmentID, value(o.department)}
		}
		if o.lead != nil {
			one.Lead = leads[*o.lead]
		}
		if set.On && o.status == open {
			address := s.Origin(r) + "/careers/" + text(o.id)
			one.URL = &address
		}
		answer = append(answer, one)
	}
	httpapi.JSON(w, http.StatusOK, answer)
	return nil
}

// leaders are those who lead the openings. Their job is only there for who may see it.
func (s *Service) leaders(r *http.Request, v *access.Viewer, openings []*opening) (map[int64]*leader, error) {
	ids := []int64{}
	for _, o := range openings {
		if o.lead != nil {
			ids = append(ids, *o.lead)
		}
	}
	job := fields.Find("jobTitle")
	records, err := employees.LoadAll(r.Context(), s.DB, v.Today, []*fields.Field{fields.Find("firstName"), fields.Find("lastName"), job}, ids)
	if err != nil {
		return nil, err
	}
	all := map[int64]*leader{}
	for _, e := range records {
		l := &leader{ID: e.ID, First: value(e.Values["firstName"]), Last: value(e.Values["lastName"])}
		if title := e.Values["jobTitle"]; title != nil && v.Field(e.ID, job) >= access.View {
			l.JobTitle = &labeled{Label: *title}
		}
		all[e.ID] = l
	}
	return all, nil
}
