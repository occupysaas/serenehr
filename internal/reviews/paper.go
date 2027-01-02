package reviews

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/occupysaas/serenehr/internal/access"
	"github.com/occupysaas/serenehr/internal/goals"
	"github.com/occupysaas/serenehr/internal/httpapi"
)

const (
	longAnswer = 10_000
	// mostBytes is enough for every answer of the longest form.
	mostBytes = 4 << 20
)

var (
	errNoPaper = httpapi.Fail(http.StatusNotFound, "There is nothing to write here.")
	errAccount = conflict("account", "This was opened by somebody else.")
	errFinal   = conflict("final", "This is final. Take it back first.")
	errOpened  = conflict("opened", "Both sides can read this, so it can't change anymore.")
)

type answer struct {
	Question string `json:"question"`
	Text     string `json:"text"`
	Level    *int   `json:"level"`
}

// sheet is a paper with what is in it.
type sheet struct {
	paper
	version  int
	finalAt  *time.Time
	lastSave string
	note     string
	overall  *int
	answers  []answer
}

func (p *sheet) state() string { return Duty{Begun: p != nil, Done: p != nil && p.done}.state() }

// sheets reads papers with their texts. Whoever calls it has to ask who may read them.
func sheets(ctx context.Context, db querier, where string, args ...any) ([]*sheet, error) {
	rows, err := db.Query(ctx, `SELECT p.id, p.kind, coalesce(p.writer_id, 0), p.done_at IS NOT NULL, p.set_aside_at IS NOT NULL, p.version, p.done_at, p.last_save, p.note, p.overall,
		(SELECT coalesce(jsonb_agg(jsonb_build_object('question', a.question_id::text, 'text', a.text, 'level', a.level) ORDER BY q.position), '[]')
			FROM review_answers a JOIN review_questions q ON q.id = a.question_id WHERE a.paper_id = p.id) FROM review_papers p `+where, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*sheet, error) {
		p := &sheet{}
		return p, row.Scan(&p.id, &p.kind, &p.writer, &p.done, &p.aside, &p.version, &p.finalAt, &p.lastSave, &p.note, &p.overall, &p.answers)
	})
}

// place is what the path of a paper says.
type place struct {
	round, about int64
	kind         Kind
}

func placeOf(req *http.Request) (place, error) {
	round, one := httpapi.ParseID(req.PathValue("round"))
	about, two := httpapi.ParseID(req.PathValue("employee"))
	kind := Kind(req.PathValue("kind"))
	if !one || !two || !slices.Contains([]Kind{Self, Manager, Note}, kind) {
		return place{}, errNoPaper
	}
	return place{round, about, kind}, nil
}

// desk is where the viewer writes about somebody.
type desk struct {
	round *round
	board *board
	duty  duty
	// has says whether the viewer is who writes it now.
	has bool
	// sheet is the viewer's own, or nil before the first word.
	sheet *sheet
}

// deskOf finds what the viewer writes or wrote at a place. Whoever has nothing to do with it
// isn't told whether it exists.
func deskOf(ctx context.Context, db querier, v *access.Viewer, at place, lock string) (*desk, error) {
	if v.Employee == 0 || v.NotHere() {
		return nil, errNoPaper
	}
	rounds, err := load(ctx, db, "WHERE r.id = $1 AND r.started_at IS NOT NULL"+lock, at.round)
	if err != nil {
		return nil, err
	}
	if len(rounds) == 0 {
		return nil, errNoPaper
	}
	d := &desk{round: rounds[0], duty: duty{rounds[0], at.about, Duty{Kind: at.kind}}}
	if lock != "" {
		// Two sides who are done at the same moment would otherwise not know of each other.
		if _, err := db.Exec(ctx, "SELECT FROM review_people WHERE round_id = $1 AND employee_id = $2 FOR UPDATE", at.round, at.about); err != nil {
			return nil, err
		}
	}
	if d.board, err = boardFor(ctx, db, d.round, v.Today, at.about); err != nil {
		return nil, err
	}
	for _, one := range d.board.standings[at.about].Duties {
		if one.Kind == at.kind && one.Writer == v.Employee {
			d.duty.Duty, d.has = one, true
		}
	}
	own, err := sheets(ctx, db, "WHERE p.round_id = $1 AND p.employee_id = $2 AND p.kind = $3 AND p.writer_id = $4", at.round, at.about, at.kind, v.Employee)
	if err != nil {
		return nil, err
	}
	if len(own) > 0 {
		d.sheet = own[0]
	}
	if !d.has && d.sheet == nil {
		return nil, errNoPaper
	}
	return d, nil
}

func (d *desk) opened() bool { return d.board.standings[d.duty.about].Opened }

func (d *desk) canWrite() bool {
	return d.has && !d.opened() && d.round.state() == running && (d.sheet == nil || !d.sheet.done)
}

// writing is a transaction in which the viewer changes what they write. Nobody ends the round,
// decides about the person, or writes about them in it. writer is who opened the page, if it says
// so: another account may have signed in since, whose text this isn't.
func (s *Service) writing(req *http.Request, v *access.Viewer, writer string, do func(pgx.Tx, *desk) error) error {
	at, err := placeOf(req)
	if err != nil {
		return err
	}
	if writer != "" && writer != text(v.Employee) {
		return errAccount
	}
	return pgx.BeginFunc(req.Context(), s.DB, func(tx pgx.Tx) error {
		d, err := deskOf(req.Context(), tx, v, at, " FOR SHARE")
		switch {
		case err != nil:
			return err
		case d.round.state() == ended:
			return errEnded
		case d.opened():
			return errOpened
		case !d.has:
			return errNoPaper
		}
		return do(tx, d)
	})
}

// change is what somebody typed since the last save. null takes a rating away.
type change struct {
	Version *int   `json:"version"`
	Save    string `json:"save"`
	Writer  string `json:"writer"`
	Answers []struct {
		Question string          `json:"question"`
		Text     *string         `json:"text"`
		Level    json.RawMessage `json:"level"`
	} `json:"answers"`
	Rating json.RawMessage `json:"rating"`
	Note   *string         `json:"note"`
}

type saved struct {
	State   string `json:"state"`
	Version int    `json:"version"`
}

// levelIn reads a level, or nil for null.
func (f *form) levelIn(raw json.RawMessage) (*int, bool) {
	var level *int
	if json.Unmarshal(raw, &level) != nil || level != nil && (*level < 0 || *level >= len(f.Levels)) {
		return nil, false
	}
	return level, true
}

func blank(text string) bool { return strings.TrimSpace(text) == "" }

func badText(text string) string {
	switch {
	case utf8.RuneCountInString(text) > longAnswer:
		return fmt.Sprintf("It can have at most %d characters.", longAnswer)
	case strings.Contains(text, "\x00"):
		return "It has a character that can't be kept."
	}
	return ""
}

// read says what the change means for a form, and whether there is anything in it.
func (c *change) read(f form, kind Kind) (answers []answer, rating *int, content bool, err error) {
	wrong := map[string]string{}
	for _, a := range c.Answers {
		name := "question." + a.Question
		i := slices.IndexFunc(f.Questions, func(q question) bool { return q.ID == a.Question })
		if i < 0 {
			wrong[name] = "There is no such question."
			continue
		}
		one := answer{Question: a.Question}
		ok := true
		if f.Questions[i].Kind == "scale" {
			one.Level, ok = f.levelIn(a.Level)
			if !ok || a.Text != nil {
				wrong[name] = "It must be a level."
			}
		} else if a.Text == nil || a.Level != nil {
			wrong[name] = "It must be a text."
		} else if bad := badText(*a.Text); bad != "" {
			wrong[name] = bad
		} else if !blank(*a.Text) {
			one.Text = *a.Text
		}
		content = content || one.Text != "" || one.Level != nil
		answers = append(answers, one)
	}
	if c.Rating != nil {
		ok := false
		if rating, ok = f.levelIn(c.Rating); !ok || !f.Overall {
			wrong["rating"] = "It must be a level."
		}
	}
	if c.Note != nil {
		if bad := badText(*c.Note); kind != Note {
			wrong["note"] = "This isn't a note."
		} else if bad != "" {
			wrong["note"] = bad
		}
		content = content || !blank(*c.Note)
	}
	if c.Version == nil {
		wrong["version"] = "It is missing."
	}
	if c.Save == "" || len(c.Save) > 100 {
		wrong["save"] = "It must be an id of this save."
	}
	if len(wrong) > 0 {
		err = httpapi.Invalid(wrong)
	}
	return answers, rating, content || rating != nil, err
}

// save keeps what somebody typed. The first word begins the paper.
func (s *Service) save(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	body, err := httpapi.ReadUpTo[change](w, req, mostBytes)
	if err != nil {
		return err
	}
	ctx := req.Context()
	var done saved
	if err := s.writing(req, v, body.Writer, func(tx pgx.Tx, d *desk) error {
		p := d.sheet
		if p != nil && p.done {
			return errFinal
		}
		answers, rating, content, err := body.read(d.duty.form(), d.duty.Kind)
		if err != nil {
			return err
		}
		version := 0
		if p != nil {
			version = p.version
			if p.lastSave == body.Save {
				done = saved{p.state(), version}
				return nil
			}
		}
		if *body.Version != version {
			return errChanged
		}
		if p == nil {
			if !content {
				done = saved{p.state(), 0}
				return nil
			}
			p = &sheet{paper: paper{kind: d.duty.Kind, writer: v.Employee}}
			if err := tx.QueryRow(ctx, "INSERT INTO review_papers (round_id, employee_id, kind, writer_id, version) VALUES ($1, $2, $3, $4, 0) RETURNING id",
				d.round.id, d.duty.about, p.kind, p.writer).Scan(&p.id); err != nil {
				return err
			}
		}
		if err := p.fill(ctx, tx, answers); err != nil {
			return err
		}
		done = saved{p.state(), version + 1}
		// What somebody else had got for a while is theirs again.
		_, err = tx.Exec(ctx, `UPDATE review_papers SET version = version + 1, last_save = $2, set_aside_at = NULL, note = coalesce($3, note),
			overall = CASE WHEN $4 THEN $5 ELSE overall END WHERE id = $1`, p.id, body.Save, body.Note, body.Rating != nil, rating)
		return err
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, done)
	return nil
}

func (p *sheet) fill(ctx context.Context, tx pgx.Tx, answers []answer) error {
	b := &pgx.Batch{}
	for _, a := range answers {
		if a.Text == "" && a.Level == nil {
			b.Queue("DELETE FROM review_answers WHERE paper_id = $1 AND question_id = $2::text::bigint", p.id, a.Question)
			continue
		}
		b.Queue(`INSERT INTO review_answers (paper_id, question_id, text, level) VALUES ($1, $2::text::bigint, $3, $4)
			ON CONFLICT (paper_id, question_id) DO UPDATE SET text = excluded.text, level = excluded.level`, p.id, a.Question, a.Text, a.Level)
	}
	return tx.SendBatch(ctx, b).Close()
}

// earlierText is what somebody had written as the manager's review before somebody else got it.
type earlierText struct {
	Questions []question `json:"questions"`
	Levels    []level    `json:"levels"`
	Answers   []answer   `json:"answers"`
	Rating    *int       `json:"rating"`
}

type noteText struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// paper shows the viewer what they write, with what helps them: goals, and notes that are final.
func (s *Service) paper(w http.ResponseWriter, req *http.Request, v *access.Viewer) error {
	at, err := placeOf(req)
	if err != nil {
		return err
	}
	type subject struct {
		person
		Job string `json:"jobTitle"`
	}
	page := struct {
		Round roundName `json:"round"`
		Kind  Kind      `json:"kind"`
		About subject   `json:"about"`
		Due   string    `json:"due"`
		// Writer is the viewer, whom a save then names.
		Writer   string `json:"writer"`
		State    string `json:"state"`
		CanWrite bool   `json:"canWrite"`
		form
		Version int      `json:"version"`
		Answers []answer `json:"answers"`
		Rating  *int     `json:"rating"`
		Note    string   `json:"note"`
		// Earlier is only for the writer of a note.
		Earlier *earlierText `json:"earlierText"`
		Notes   []noteText   `json:"notes"`
		Goals   []goals.Line `json:"goals"`
		// OtherFinal is the only thing that one side knows of the other. It is nil if there is none.
		OtherFinal *bool `json:"otherFinal"`
		Opened     bool  `json:"opened"`
	}{Answers: []answer{}, Notes: []noteText{}, Goals: []goals.Line{}}
	ctx := req.Context()
	if err := s.atOnce(ctx, func(tx pgx.Tx) error {
		d, err := deskOf(ctx, tx, v, at, "")
		if err != nil {
			return err
		}
		ids := []int64{at.about}
		for _, p := range d.board.papers[at.about] {
			ids = append(ids, p.writer)
		}
		names, err := named(ctx, tx, v.Today, ids)
		if err != nil {
			return err
		}
		page.Round, page.Kind, page.About, page.Due = nameOf(d.round), at.kind, subject{names[at.about].person, names[at.about].job}, d.round.due(d.board.choices[at.about], at.kind)
		page.form, page.CanWrite, page.State = d.duty.form(), d.canWrite(), d.sheet.state()
		page.Writer, page.OtherFinal, page.Opened = text(v.Employee), d.otherFinal(), d.opened()
		if p := d.sheet; p != nil {
			page.Version, page.Answers, page.Rating, page.Note = p.version, p.answers, p.overall, p.note
		}
		if at.kind == Note {
			aside, err := sheets(ctx, tx, "WHERE p.round_id = $1 AND p.employee_id = $2 AND p.kind = 'manager' AND p.writer_id = $3 AND p.set_aside_at IS NOT NULL", at.round, at.about, v.Employee)
			if err != nil {
				return err
			}
			for _, p := range aside {
				f := duty{d.round, at.about, Duty{Kind: Manager}}.form()
				page.Earlier = &earlierText{f.Questions, f.Levels, p.answers, p.overall}
			}
			return nil
		}
		if at.kind == Manager && d.has {
			found, err := d.board.readable(ctx, tx, v, at.round, at.about)
			if err != nil {
				return err
			}
			for _, p := range found {
				if p.kind == Note {
					page.Notes = append(page.Notes, noteText{writerOf(names, p.writer), p.note})
				}
			}
		}
		if d.has {
			page.Goals, err = goals.Of(ctx, tx, v, at.about, d.round.starts, d.round.ends)
		}
		return err
	}); err != nil {
		return err
	}
	httpapi.JSON(w, http.StatusOK, page)
	return nil
}

// otherFinal says whether the other side is done, if there is one. Who doesn't write anymore isn't
// a side.
func (d *desk) otherFinal() *bool {
	other := map[Kind]Kind{Self: Manager, Manager: Self}[d.duty.Kind]
	c := d.board.choices[d.duty.about]
	if !d.has || other == "" || !d.round.asks(string(other)) || c != nil && (other == Self && !c.self || other == Manager && !c.manager) {
		return nil
	}
	done := d.board.final(d.duty.about, other)
	return &done
}
