package notifications_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/occupysaas/serenehr/internal/approvals"
	"github.com/occupysaas/serenehr/internal/auth"
	"github.com/occupysaas/serenehr/internal/company"
	"github.com/occupysaas/serenehr/internal/mail"
	"github.com/occupysaas/serenehr/internal/mail/mailtest"
	"github.com/occupysaas/serenehr/internal/notifications"
	"github.com/occupysaas/serenehr/internal/server"
	"github.com/occupysaas/serenehr/internal/store"
)

type env struct {
	t       *testing.T
	db      *pgxpool.Pool
	smtp    *mailtest.Server
	sender  *mail.Sender
	handler http.Handler
	svc     *notifications.Service
	now     time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	url := os.Getenv("SERENEHR_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set SERENEHR_TEST_DATABASE_URL to run database tests")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	name := "test_n1_" + strings.ToLower(strings.NewReplacer("/", "_", "-", "_", " ", "_").Replace(t.Name()))
	if len(name) > 55 {
		name = name[:55]
	}
	name += "_" + time.Now().Format("150405")
	if _, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	// Replace database name in URL.
	slash := strings.LastIndex(url, "/")
	dbURL := url[:slash+1] + name
	db, err := store.Open(ctx, dbURL)
	if err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = admin.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		admin.Close()
	})

	smtp := mailtest.New(t)
	sender, err := mail.New(mail.Config{
		Addr: smtp.Addr,
		From: "SereneHR <hr@example.com>",
		TLS:  "off",
	}, "https://hr.example.com")
	if err != nil {
		t.Fatal(err)
	}
	ours := &company.Company{Currency: "USD", Zone: time.UTC}
	e := &env{
		t:      t,
		db:     db,
		smtp:   smtp,
		sender: sender,
		now:    time.Now().UTC().Add(2 * time.Minute),
	}
	e.svc = &notifications.Service{
		DB:      db,
		Company: ours,
		Mail:    sender,
		Site:    "https://hr.example.com",
		Now:     func() time.Time { return e.now },
	}
	h, err := server.New(server.Config{
		App:     fstest.MapFS{"index.html": {Data: []byte("<p>ok</p>")}},
		DB:      db,
		URL:     "https://hr.example.com",
		Company: ours,
		Mail:    sender,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.handler = h
	return e
}

func (e *env) addUser(email, name string, admin bool) (userID, token string) {
	e.t.Helper()
	ctx := context.Background()
	id, err := auth.AddUser(ctx, e.db, auth.User{Email: email, Name: name, Administrator: admin}, "correct-horse-battery")
	if err != nil {
		e.t.Fatal(err)
	}
	// Create an API token directly via HTTP session sign-in.
	rec := e.call("POST", "/api/serenehr/1/session", "", `{"email":"`+email+`","password":"correct-horse-battery"}`)
	if rec.Code != 200 {
		e.t.Fatalf("sign in %s: %d %s", email, rec.Code, rec.Body.String())
	}
	cookie := rec.Result().Cookies()[0]
	req := httptest.NewRequest("POST", "https://hr.example.com/api/serenehr/1/tokens", strings.NewReader(`{"name":"test"}`))
	req.AddCookie(cookie)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://hr.example.com")
	tokRec := httptest.NewRecorder()
	e.handler.ServeHTTP(tokRec, req)
	if tokRec.Code != 201 {
		e.t.Fatalf("create token %s: %d %s", email, tokRec.Code, tokRec.Body.String())
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &out); err != nil {
		e.t.Fatal(err)
	}
	return id, out.Token
}

func (e *env) call(method, path, token, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(method, "https://hr.example.com"+path, bytes.NewBufferString(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.handler.ServeHTTP(rec, req)
	return rec
}

func (e *env) addEmployee(adminTok, first, last, email, managerID string) string {
	e.t.Helper()
	payload := map[string]any{
		"firstName": first,
		"lastName":  last,
		"workEmail": email,
		"hireDate":  "2025-01-01",
	}
	raw, _ := json.Marshal(payload)
	rec := e.call("POST", "/api/v1/employees", adminTok, string(raw))
	if rec.Code != 201 {
		e.t.Fatalf("add employee %s: %d %s", first, rec.Code, rec.Body.String())
	}
	var out struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if email != "" {
		r := e.call("PUT", "/api/serenehr/1/employees/"+out.ID+"/account", adminTok, `{"email":"`+email+`"}`)
		if r.Code != 200 && r.Code != 204 {
			e.t.Fatalf("link account %s: %d %s", email, r.Code, r.Body.String())
		}
	}
	if managerID != "" {
		_, err := e.db.Exec(context.Background(),
			`INSERT INTO job_rows (employee_id, starts, manager_id) VALUES ($1::bigint, '2025-01-01', $2::bigint)`,
			out.ID, managerID)
		if err != nil {
			e.t.Fatal(err)
		}
	}
	return out.ID
}

func (e *env) setupTimeOff(adminTok, empID string) string {
	e.t.Helper()
	r := e.call("POST", "/api/serenehr/1/time-off/types", adminTok, `{"name":"Vacation","units":"days"}`)
	if r.Code != 201 {
		e.t.Fatalf("add type: %d %s", r.Code, r.Body.String())
	}
	var typ struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &typ)
	r = e.call("POST", "/api/serenehr/1/time-off/types/"+typ.ID+"/policies", adminTok, `{"name":"Unlimited","kind":"discretionary"}`)
	if r.Code != 201 {
		e.t.Fatalf("add policy: %d %s", r.Code, r.Body.String())
	}
	var pol struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &pol)
	r = e.call("PUT", "/api/v1_1/employees/"+empID+"/time_off/policies", adminTok, `[{"timeOffPolicyId":`+pol.ID+`,"accrualStartDate":"2025-01-01"}]`)
	if r.Code != 200 {
		e.t.Fatalf("assign policy: %d %s", r.Code, r.Body.String())
	}
	return typ.ID
}

func decodeSubject(t *testing.T, raw string) string {
	t.Helper()
	dec := new(mime.WordDecoder)
	out, err := dec.DecodeHeader(raw)
	if err != nil {
		t.Fatalf("decode subject %q: %v", raw, err)
	}
	return out
}

func TestEmailPrivacyNoUserWords(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "AdminBoss", true)
	_, mgrTok := e.addUser("mgr@example.com", "Magdalena SecretBoss", false)
	_, empTok := e.addUser("emp@example.com", "Zephyr Confidential", false)

	mgrID := e.addEmployee(adminTok, "Magdalena", "SecretBoss", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Zephyr", "Confidential", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	// Submit time-off request with sensitive user-supplied note.
	r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-03-15","end":"2027-03-16","timeOffTypeId":"`+typeID+`","notes":[{"from":"employee","note":"PRIVATE_MEDICAL_SURGERY_NOTE"}]}`)
	if r.Code != 201 {
		t.Fatalf("request time off: %d %s", r.Code, r.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &created)

	// Process waiting email to manager.
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Manager refuses with sensitive approver note.
	dec := e.call("PUT", "/api/v1/time_off/requests/"+formatInt(created.ID)+"/status", mgrTok,
		`{"status":"denied","note":"SENSITIVE_PAY_REASON_99999"}`)
	if dec.Code != 200 {
		t.Fatalf("refuse request: %d %s", dec.Code, dec.Body.String())
	}

	// Process decision email to requester.
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	// Also test E6 change request (ask + refuse) for zero user-supplied words.
	cr := e.call("POST", "/api/serenehr/1/employees/"+empID+"/details", empTok,
		`{"fields":{"firstName":"SecretNewName"},"note":"PRIVATE_E6_EMPLOYEE_NOTE"}`)
	if cr.Code != 200 {
		t.Fatalf("E6 change request: %d %s", cr.Code, cr.Body.String())
	}
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var crApprovalID int64
	if err := e.db.QueryRow(context.Background(),
		`SELECT approval_id FROM change_requests WHERE employee_id = $1::bigint ORDER BY approval_id DESC LIMIT 1`,
		empID).Scan(&crApprovalID); err != nil {
		t.Fatal(err)
	}
	crDec := e.call("PUT", "/api/serenehr/1/change-requests/"+formatInt(crApprovalID), adminTok,
		`{"status":"refused","note":"SENSITIVE_E6_REFUSAL_REASON"}`)
	if crDec.Code != 200 {
		t.Fatalf("refuse E6 change request: %d %s", crDec.Code, crDec.Body.String())
	}
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	msgs := e.smtp.Messages()
	if len(msgs) != 4 {
		t.Fatalf("got %d emails, want 4 (timeOff waiting+refused, E6 waiting+refused)", len(msgs))
	}
	forbidden := []string{
		"Zephyr", "Confidential", "Magdalena", "SecretBoss",
		"PRIVATE_MEDICAL_SURGERY_NOTE", "SENSITIVE_PAY_REASON_99999",
		"SecretNewName", "PRIVATE_E6_EMPLOYEE_NOTE", "SENSITIVE_E6_REFUSAL_REASON",
		"Vacation", "firstName", "2027-03-15",
	}
	for i, m := range msgs {
		hdr, text, page := mailtest.Read(t, m.Data)
		subj := decodeSubject(t, hdr.Get("Subject"))
		full := subj + "\n" + m.Data + "\n" + text + "\n" + page
		for _, bad := range forbidden {
			if strings.Contains(full, bad) {
				t.Errorf("email #%d leaked forbidden string %q in:\nSubject: %s\nText: %s", i, bad, subj, text)
			}
		}
	}
	if msgs[0].To != "mgr@example.com" {
		t.Errorf("first email to %q, want mgr@example.com", msgs[0].To)
	}
	if msgs[1].To != "emp@example.com" {
		t.Errorf("second email to %q, want emp@example.com", msgs[1].To)
	}
	// Verify E6 own-details decision links directly to the employee's own profile (/people?employee=<id>).
	_, _, page3 := mailtest.Read(t, msgs[3].Data)
	wantDetailsLink := "https://hr.example.com/people?employee=" + empID
	if !strings.Contains(page3, wantDetailsLink) {
		t.Errorf("E6 decision email link missing %q in:\n%s", wantDetailsLink, page3)
	}
}

func TestTerminatedEmployeeGetsZeroEmails(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, mgrTok := e.addUser("mgr@example.com", "Manager", false)
	_, empTok := e.addUser("former@example.com", "Former Employee", false)

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Former", "Employee", "former@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-03-18","end":"2027-03-19","timeOffTypeId":"`+typeID+`"}`)
	if r.Code != 201 {
		t.Fatalf("create request: %d %s", r.Code, r.Body.String())
	}
	var created struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(r.Body.Bytes(), &created)

	// Terminate the employee effective yesterday while keeping their user account active (able to sign in per E1 known gap).
	var termStatusID int64
	if err := e.db.QueryRow(context.Background(),
		`SELECT id FROM list_options WHERE list = 'employmentHistoryStatus' AND lower(name) = 'terminated'`).Scan(&termStatusID); err != nil {
		t.Fatal(err)
	}
	yesterday := e.now.AddDate(0, 0, -1).Format(time.DateOnly)
	if _, err := e.db.Exec(context.Background(),
		`INSERT INTO status_rows (employee_id, starts, status_id) VALUES ($1::bigint, $2::text::date, $3)`,
		empID, yesterday, termStatusID); err != nil {
		t.Fatal(err)
	}

	// Verify account can still sign in!
	sess := e.call("GET", "/api/serenehr/1/session", empTok, "")
	if sess.Code != 200 || !strings.Contains(sess.Body.String(), "former@example.com") {
		t.Fatalf("expected terminated employee account to still sign in, got %d %s", sess.Code, sess.Body.String())
	}

	// Manager approves the request.
	dec := e.call("PUT", "/api/v1/time_off/requests/"+formatInt(created.ID)+"/status", mgrTok, `{"status":"approved"}`)
	if dec.Code != 200 {
		t.Fatalf("approve request: %d %s", dec.Code, dec.Body.String())
	}

	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	for _, m := range e.smtp.Messages() {
		if m.To == "former@example.com" {
			t.Fatalf("terminated employee received email: %+v", m)
		}
	}
}

func TestDynamicDecidersStandInAtSendTime(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, _ = e.addUser("mgr@example.com", "Manager", false)
	_, standInTok := e.addUser("standin@example.com", "StandIn", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	standInID := e.addEmployee(adminTok, "Stand", "In", "standin@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-03-22","end":"2027-03-23","timeOffTypeId":"`+typeID+`"}`)
	if r.Code != 201 {
		t.Fatalf("create request: %d %s", r.Code, r.Body.String())
	}

	// BEFORE worker sends, add stand-in covering today.
	today := e.now.Format(time.DateOnly)
	endStandIn := e.now.AddDate(0, 0, 10).Format(time.DateOnly)
	if _, err := e.db.Exec(context.Background(),
		`INSERT INTO stand_ins (employee_id, stand_in_id, starts, ends) VALUES ($1::bigint, $2::bigint, $3::text::date, $4::text::date)`,
		mgrID, standInID, today, endStandIn); err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}

	var gotStandIn bool
	for _, m := range e.smtp.Messages() {
		if m.To == "standin@example.com" {
			gotStandIn = true
		}
	}
	if !gotStandIn {
		t.Fatalf("stand-in did not receive email when resolved at send time; got %+v", e.smtp.Messages())
	}

	// Stand-in also received an in-app notification!
	list := e.call("GET", "/api/serenehr/1/notifications", standInTok, "")
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"approvalWaiting"`) {
		t.Fatalf("stand-in missing in-app notification: %d %s", list.Code, list.Body.String())
	}
}

func TestEditRecreateNoDoubleEmail(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, _ = e.addUser("mgr@example.com", "Manager", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	// 1. Submit initial time-off request and send its waiting email.
	r1 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-03-22","end":"2027-03-23","timeOffTypeId":"`+typeID+`"}`)
	if r1.Code != 201 {
		t.Fatalf("req 1: %d %s", r1.Code, r1.Body.String())
	}
	var c1 struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(r1.Body.Bytes(), &c1)

	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.smtp.Messages()) != 1 {
		t.Fatalf("want 1 email after initial submit, got %d", len(e.smtp.Messages()))
	}

	// 2. Two consecutive edit-recreates (A -> B -> C), even with reminders disabled, must NOT double-email!
	if r := e.call("PUT", "/api/serenehr/1/notification-settings", adminTok, `{"reminders":false}`); r.Code != 200 {
		t.Fatalf("disable reminders: %d %s", r.Code, r.Body.String())
	}
	r2 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-03-22","end":"2027-03-24","timeOffTypeId":"`+typeID+`","previousRequest":"`+formatInt(c1.ID)+`"}`)
	if r2.Code != 201 {
		t.Fatalf("req 2: %d %s", r2.Code, r2.Body.String())
	}
	var c2 struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(r2.Body.Bytes(), &c2)
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	r3 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-03-22","end":"2027-03-25","timeOffTypeId":"`+typeID+`","previousRequest":"`+formatInt(c2.ID)+`"}`)
	if r3.Code != 201 {
		t.Fatalf("req 3: %d %s", r3.Code, r3.Body.String())
	}
	var c3 struct {
		ID int64 `json:"id"`
	}
	_ = json.Unmarshal(r3.Body.Bytes(), &c3)
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(e.smtp.Messages()) != 1 {
		t.Fatalf("2 consecutive edit-recreates sent duplicate email! got %d emails", len(e.smtp.Messages()))
	}

	// 2b. Auto-approved edit-replace by admin clears unread notifications and supersedes pending deliveries.
	r4 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", adminTok,
		`{"status":"approved","start":"2027-03-22","end":"2027-03-25","timeOffTypeId":"`+typeID+`","previousRequest":"`+formatInt(c3.ID)+`"}`)
	if r4.Code != 201 {
		t.Fatalf("auto-approved replace: %d %s", r4.Code, r4.Body.String())
	}
	var leakedUnread int
	if err := e.db.QueryRow(context.Background(),
		`SELECT count(*) FROM notifications WHERE entity_kind = 'timeOff' AND read_at IS NULL`).Scan(&leakedUnread); err != nil {
		t.Fatal(err)
	}
	if leakedUnread != 0 {
		t.Fatalf("auto-approved edit-replace leaked %d unread waiting notifications", leakedUnread)
	}

	// 3. Also test E6 change request edit-recreate before first send -> only 1 email total.
	e.call("POST", "/api/serenehr/1/employees/"+empID+"/details", empTok, `{"fields":{"firstName":"WorkerA"}}`)
	e.call("POST", "/api/serenehr/1/employees/"+empID+"/details", empTok, `{"fields":{"firstName":"WorkerB"}}`)
	before := len(e.smtp.Messages())
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(e.smtp.Messages()) - before; got != 1 {
		t.Fatalf("E6 edit-recreate sent %d emails, want 1", got)
	}
}

func TestBackupRestoreStaleEmailsAndBusinessDays(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	mgrUID, _ := e.addUser("mgr@example.com", "Manager", false)
	empUID, _ := e.addUser("emp@example.com", "Worker", false)

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)

	// Custom 4-day work week for manager (Mon-Thu, Fri off) + holiday on Tue 2027-03-02.
	if _, err := e.db.Exec(context.Background(),
		`INSERT INTO week_rows (employee_id, starts, hours) VALUES ($1::bigint, '2025-01-01', '8,8,8,8,0,0,0')`, mgrID); err != nil {
		t.Fatal(err)
	}
	h := e.call("POST", "/api/v1/holidays", adminTok,
		`{"name":"Spring Day","startDate":"2027-03-02","endDate":"2027-03-02","audience":{"mode":"ALL_EMPLOYEES"}}`)
	if h.Code != 201 {
		t.Fatalf("add holiday: %d %s", h.Code, h.Body.String())
	}

	// From Mon 2027-03-01, 3 business days for mgr: Tue(hol), Wed(1), Thu(2), Fri(off), Sat(off), Sun(off), Mon 2027-03-08(3)!
	var mgrInt int64
	_, _ = json.Marshal(mgrID)
	mgrInt = parseInt(mgrID)
	gotDay, err := notifications.AddBusinessDays(context.Background(), e.db, mgrInt, "2027-03-01", 3, "2027-03-01")
	if err != nil {
		t.Fatal(err)
	}
	if gotDay != "2027-03-08" {
		t.Fatalf("AddBusinessDays = %s, want 2027-03-08 (skipping Tue holiday + Fri/Sat/Sun off)", gotDay)
	}

	// Backup-restore guard: stale (>24h) non-reminder email is skipped, while open reminder sends once.
	ctx := context.Background()
	var appID int64
	if err := pgx.BeginFunc(ctx, e.db, func(tx pgx.Tx) error {
		var err error
		appID, err = approvals.Start(ctx, tx, "timeOff", parseInt(empID), empUID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	oldTime := e.now.Add(-36 * time.Hour)
	if _, err := e.db.Exec(ctx,
		`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, user_id, link, scheduled_for)
		 VALUES ($1, 'timeOff', 1, $2, '/time-off', $3)`,
		notifications.KindRequestApproved, empUID, oldTime); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(ctx,
		`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, approval_id, reminder_num, link, scheduled_for)
		 VALUES ($1, 'timeOff', 1, $2, 1, '/approvals', $3)`,
		notifications.KindApprovalReminder, appID, oldTime); err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}

	msgs := e.smtp.Messages()
	if len(msgs) != 1 || msgs[0].To != "mgr@example.com" {
		t.Fatalf("want only 1 open reminder email to mgr (stale decision skipped), got %+v", msgs)
	}

	// Backup-restore guard for stale (>24h) approvalWaiting on a STILL-OPEN approval:
	// sends 0 immediate stale emails AND schedules 1 future approvalReminder (#1) so it isn't abandoned!
	var openAppID int64
	if err := pgx.BeginFunc(ctx, e.db, func(tx pgx.Tx) error {
		var err error
		openAppID, err = approvals.Start(ctx, tx, "timeOff", parseInt(empID), empUID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(ctx,
		`INSERT INTO notification_deliveries (kind, entity_kind, entity_id, approval_id, link, scheduled_for)
		 VALUES ($1, 'timeOff', 2, $2, '/approvals', $3)`,
		notifications.KindApprovalWaiting, openAppID, oldTime); err != nil {
		t.Fatal(err)
	}
	beforeStale := len(e.smtp.Messages())
	if _, err := e.svc.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if got := len(e.smtp.Messages()) - beforeStale; got != 0 {
		t.Fatalf("stale approvalWaiting sent %d immediate emails, want 0", got)
	}
	var futureReminders int
	if err := e.db.QueryRow(ctx,
		`SELECT count(*) FROM notification_deliveries
		 WHERE approval_id = $1 AND kind = $2 AND status = 'pending' AND reminder_num = 1 AND scheduled_for > $3`,
		openAppID, notifications.KindApprovalReminder, e.now).Scan(&futureReminders); err != nil {
		t.Fatal(err)
	}
	if futureReminders != 1 {
		t.Fatalf("stale approvalWaiting on open approval scheduled %d future reminders, want 1", futureReminders)
	}
	_ = mgrUID

	// Company reminders toggle off (admin only -> non-admin gets 403).
	if r := e.call("PUT", "/api/serenehr/1/notification-settings", "", `{"reminders":false}`); r.Code != 401 {
		t.Fatalf("anon settings: got %d, want 401", r.Code)
	}
	if r := e.call("PUT", "/api/serenehr/1/notification-settings", adminTok, `{"reminders":false}`); r.Code != 200 {
		t.Fatalf("admin settings: got %d %s", r.Code, r.Body.String())
	}
}

func TestIdempotentRetryMessageIDAndPreferencesAndIsolation(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, mgrTok := e.addUser("mgr@example.com", "Manager", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)

	// Non-admin cannot change company reminder settings.
	if r := e.call("PUT", "/api/serenehr/1/notification-settings", mgrTok, `{"reminders":false}`); r.Code != 403 {
		t.Fatalf("non-admin settings: got %d, want 403", r.Code)
	}

	// Set manager's language preference to French!
	if r := e.call("PUT", "/api/serenehr/1/notification-preferences", mgrTok, `{"language":"fr","email":true}`); r.Code != 200 {
		t.Fatalf("set pref fr: %d %s", r.Code, r.Body.String())
	}

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-03-25","end":"2027-03-26","timeOffTypeId":"`+typeID+`"}`)
	if r.Code != 201 {
		t.Fatalf("create request: %d %s", r.Code, r.Body.String())
	}

	// Simulate SMTP drop after DATA (ErrUnsure) so first attempt fails after persisting Message-ID.
	e.smtp.Answer(".", "")
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var persistedID string
	if err := e.db.QueryRow(context.Background(), `SELECT message_id FROM notification_sent LIMIT 1`).Scan(&persistedID); err != nil {
		t.Fatalf("expected persisted message_id before retry: %v", err)
	}

	// Restore SMTP, advance clock past backoff, retry -> must reuse identical Message-ID and write in French!
	e.smtp.Answer(".", "ok")
	e.now = e.now.Add(5 * time.Minute)
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs := e.smtp.Messages()
	if len(msgs) != 1 {
		t.Fatalf("want 1 email after retry, got %d", len(msgs))
	}
	hdr, text, _ := mailtest.Read(t, msgs[0].Data)
	wantMsgID := "<" + persistedID + "@hr.example.com>"
	if got := hdr.Get("Message-ID"); got != wantMsgID {
		t.Errorf("Message-ID = %q, want %q", got, wantMsgID)
	}
	wantFr := mail.Translate("fr", "email.approvalWaiting")
	if !strings.Contains(text, wantFr) {
		t.Errorf("expected French body %q, got %q", wantFr, text)
	}

	// Cross-user isolation: emp cannot mark mgr's notification as read (404).
	list := e.call("GET", "/api/serenehr/1/notifications", mgrTok, "")
	if list.Code != 200 {
		t.Fatalf("mgr list: %d %s", list.Code, list.Body.String())
	}
	var parsed struct {
		Results []struct{ ID string } `json:"results"`
		Unread  int                   `json:"unread"`
	}
	_ = json.Unmarshal(list.Body.Bytes(), &parsed)
	if len(parsed.Results) == 0 || parsed.Unread == 0 {
		t.Fatalf("expected mgr unread notification, got %s", list.Body.String())
	}
	if r := e.call("POST", "/api/serenehr/1/notifications/"+parsed.Results[0].ID+"/read", empTok, ""); r.Code != 404 {
		t.Fatalf("cross-user mark read: got %d, want 404", r.Code)
	}
	if r := e.call("POST", "/api/serenehr/1/notifications/"+parsed.Results[0].ID+"/read", mgrTok, ""); r.Code != 200 {
		t.Fatalf("own mark read: got %d %s", r.Code, r.Body.String())
	}
}

func TestMultiRecipientPartialRefusedStillRetriesHealthyAndSchedulesReminder(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	badUID, _ := e.addUser("bad@example.com", "BadAddr", false)
	_, _ = e.addUser("good@example.com", "GoodAddr", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)

	mgrID := e.addEmployee(adminTok, "Bad", "Addr", "bad@example.com", "")
	standInID := e.addEmployee(adminTok, "Good", "Addr", "good@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	// Add stand-in so both bad@example.com and good@example.com are deciders.
	today := e.now.Format(time.DateOnly)
	endStandIn := e.now.AddDate(0, 0, 10).Format(time.DateOnly)
	if _, err := e.db.Exec(context.Background(),
		`INSERT INTO stand_ins (employee_id, stand_in_id, starts, ends) VALUES ($1::bigint, $2::bigint, $3::text::date, $4::text::date)`,
		mgrID, standInID, today, endStandIn); err != nil {
		t.Fatal(err)
	}

	r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-03-28","end":"2027-03-29","timeOffTypeId":"`+typeID+`"}`)
	if r.Code != 201 {
		t.Fatalf("create request: %d %s", r.Code, r.Body.String())
	}

	// Simulate bad@example.com permanently refused on an earlier attempt, while good@example.com
	// hits transient 451 (ErrLater) on attempt 1 -> delivery MUST stay pending and retry good@example.com!
	var delivID, appID int64
	if err := e.db.QueryRow(context.Background(),
		`SELECT id, approval_id FROM notification_deliveries WHERE kind = $1 ORDER BY id DESC LIMIT 1`,
		notifications.KindApprovalWaiting).Scan(&delivID, &appID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(context.Background(),
		`INSERT INTO notification_sent (delivery_id, user_id, message_id, refused) VALUES ($1, $2, 'pre-refused', true)`,
		delivID, badUID); err != nil {
		t.Fatal(err)
	}
	e.smtp.Answer("RCPT", "451 try later")
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := e.db.QueryRow(context.Background(),
		`SELECT status FROM notification_deliveries WHERE id = $1`, delivID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "pending" {
		t.Fatalf("delivery status after transient error = %q, want pending", status)
	}

	// Restore SMTP and advance past backoff -> good@example.com receives email and reminder #1 is scheduled!
	e.smtp.Answer("RCPT", "ok")
	e.now = e.now.Add(5 * time.Minute)
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs := e.smtp.Messages()
	if len(msgs) != 1 || msgs[0].To != "good@example.com" {
		t.Fatalf("want 1 retried email to good@example.com (bad skipped), got %+v", msgs)
	}
	var remCount int
	if err := e.db.QueryRow(context.Background(),
		`SELECT count(*) FROM notification_deliveries WHERE approval_id = $1 AND kind = $2 AND status = 'pending'`,
		appID, notifications.KindApprovalReminder).Scan(&remCount); err != nil {
		t.Fatal(err)
	}
	if remCount != 1 {
		t.Fatalf("expected 1 reminder scheduled after partial refusal + retry, got %d", remCount)
	}
}

func TestTwoWorkersSendOnce(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, _ = e.addUser("mgr@example.com", "Manager", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-04-01","end":"2027-04-02","timeOffTypeId":"`+typeID+`"}`)
	if r.Code != 201 {
		t.Fatalf("create request: %d %s", r.Code, r.Body.String())
	}

	// Run two independent Service workers concurrently against the same database.
	worker2 := &notifications.Service{
		DB:      e.db,
		Company: e.svc.Company,
		Mail:    e.sender,
		Site:    e.svc.Site,
		Now:     e.svc.Now,
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, w := range []*notifications.Service{e.svc, worker2} {
		wg.Add(1)
		go func(svc *notifications.Service) {
			defer wg.Done()
			if _, err := svc.ProcessOnce(context.Background()); err != nil {
				errs <- err
			}
		}(w)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("worker error: %v", err)
	}
	if got := len(e.smtp.Messages()); got != 1 {
		t.Fatalf("two concurrent workers sent %d emails, want 1", got)
	}
}

func TestRollbackLeavesNothing(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, _ = e.addUser("mgr@example.com", "Manager", false)
	empUID, _ := e.addUser("emp@example.com", "Worker", false)

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)

	ctx := context.Background()
	tx, err := e.db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	appID, err := approvals.Start(ctx, tx, "timeOff", parseInt(empID), empUID)
	if err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := notifications.OnApprovalStarted(ctx, tx, appID, "timeOff", 99, "/approvals", e.now.Format(time.DateOnly)); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}

	var nCount, dCount int
	if err := e.db.QueryRow(ctx, `SELECT count(*) FROM notifications`).Scan(&nCount); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow(ctx, `SELECT count(*) FROM notification_deliveries`).Scan(&dCount); err != nil {
		t.Fatal(err)
	}
	if nCount != 0 || dCount != 0 {
		t.Fatalf("rolled-back tx left notifications=%d deliveries=%d, want 0, 0", nCount, dCount)
	}
}

func TestStepMovesOnNotifiesStepTwo(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, mgrTok := e.addUser("mgr@example.com", "Manager", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)

	adminID := e.addEmployee(adminTok, "Admin", "Boss", "admin@example.com", "")
	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	// Configure 2-step approval rule for timeOff: step 0 = manager, step 1 = admin person.
	rule := e.call("PUT", "/api/serenehr/1/approval-rules/timeOff", adminTok,
		`{"steps":[{"approvers":[{"kind":"manager"}]},{"approvers":[{"kind":"person","id":"`+adminID+`"}]}]}`)
	if rule.Code != 200 && rule.Code != 204 {
		t.Fatalf("set 2-step rule: %d %s", rule.Code, rule.Body.String())
	}

	r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-04-05","end":"2027-04-06","timeOffTypeId":"`+typeID+`"}`)
	if r.Code != 201 {
		t.Fatalf("create request: %d %s", r.Code, r.Body.String())
	}
	var created struct{ ID int64 }
	_ = json.Unmarshal(r.Body.Bytes(), &created)

	// Step 0: manager gets waiting email.
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs := e.smtp.Messages()
	if len(msgs) != 1 || msgs[0].To != "mgr@example.com" {
		t.Fatalf("step 0 emails = %+v, want [mgr@example.com]", msgs)
	}

	// Manager approves step 0 -> moves to step 1 -> admin gets waiting email (not employee yet).
	dec1 := e.call("PUT", "/api/v1/time_off/requests/"+formatInt(created.ID)+"/status", mgrTok, `{"status":"approved"}`)
	if dec1.Code != 200 {
		t.Fatalf("step 0 approve: %d %s", dec1.Code, dec1.Body.String())
	}
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs = e.smtp.Messages()
	if len(msgs) != 2 || msgs[1].To != "admin@example.com" {
		t.Fatalf("step 1 emails = %+v, want second email to admin@example.com", msgs)
	}

	// Admin approves step 1 -> final approval -> employee gets requestApproved email.
	dec2 := e.call("PUT", "/api/v1/time_off/requests/"+formatInt(created.ID)+"/status", adminTok, `{"status":"approved"}`)
	if dec2.Code != 200 {
		t.Fatalf("step 1 approve: %d %s", dec2.Code, dec2.Body.String())
	}
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs = e.smtp.Messages()
	if len(msgs) != 3 || msgs[2].To != "emp@example.com" {
		t.Fatalf("final emails = %+v, want third email to emp@example.com", msgs)
	}
}

func TestNoMailServerMarksSkippedAndKeepsInApp(t *testing.T) {
	e := newEnv(t)
	e.svc.Mail = nil // simulate unconfigured SMTP

	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, mgrTok := e.addUser("mgr@example.com", "Manager", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-04-08","end":"2027-04-09","timeOffTypeId":"`+typeID+`"}`)
	if r.Code != 201 {
		t.Fatalf("create request: %d %s", r.Code, r.Body.String())
	}

	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status, lastErr string
	if err := e.db.QueryRow(context.Background(),
		`SELECT status, last_error FROM notification_deliveries WHERE kind = $1 ORDER BY id ASC LIMIT 1`,
		notifications.KindApprovalWaiting).Scan(&status, &lastErr); err != nil {
		t.Fatal(err)
	}
	if status != "skipped" {
		t.Fatalf("no-mailer delivery status = %q (err=%q), want skipped", status, lastErr)
	}
	// Manager still has the in-app notification!
	list := e.call("GET", "/api/serenehr/1/notifications", mgrTok, "")
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"approvalWaiting"`) {
		t.Fatalf("manager missing in-app notification without SMTP: %d %s", list.Code, list.Body.String())
	}
}

func TestEmailsTurnedOffAndPartialPreferencesAndRemindersOff(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, mgrTok := e.addUser("mgr@example.com", "Manager", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)

	// Default preferences: email=true, language=null (not explicitly chosen yet).
	pref0 := e.call("GET", "/api/serenehr/1/notification-preferences", mgrTok, "")
	if pref0.Code != 200 || !strings.Contains(pref0.Body.String(), `"email":true`) || !strings.Contains(pref0.Body.String(), `"language":null`) {
		t.Fatalf("default preferences = %d %s, want email:true, language:null", pref0.Code, pref0.Body.String())
	}
	// Partial update: set language only -> email stays true.
	if r := e.call("PUT", "/api/serenehr/1/notification-preferences", mgrTok, `{"language":"de"}`); r.Code != 200 || !strings.Contains(r.Body.String(), `"email":true`) || !strings.Contains(r.Body.String(), `"language":"de"`) {
		t.Fatalf("partial language pref = %d %s", r.Code, r.Body.String())
	}
	// Partial update: turn email off only -> language stays "de"!
	if r := e.call("PUT", "/api/serenehr/1/notification-preferences", mgrTok, `{"email":false}`); r.Code != 200 || !strings.Contains(r.Body.String(), `"email":false`) || !strings.Contains(r.Body.String(), `"language":"de"`) {
		t.Fatalf("partial email pref = %d %s", r.Code, r.Body.String())
	}

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-04-12","end":"2027-04-13","timeOffTypeId":"`+typeID+`"}`)
	if r.Code != 201 {
		t.Fatalf("create request: %d %s", r.Code, r.Body.String())
	}
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Email turned off -> 0 emails sent, in-app notification still present!
	if got := len(e.smtp.Messages()); got != 0 {
		t.Fatalf("user with email=false received %d emails, want 0", got)
	}
	list := e.call("GET", "/api/serenehr/1/notifications", mgrTok, "")
	if list.Code != 200 || !strings.Contains(list.Body.String(), `"approvalWaiting"`) {
		t.Fatalf("user with email=false missing in-app notification: %d %s", list.Code, list.Body.String())
	}
}

func TestReminderLimitOfThreeAndEditEdgeCases(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, mgrTok := e.addUser("mgr@example.com", "Manager", false)
	_, _ = e.addUser("standin@example.com", "StandIn", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	standInID := e.addEmployee(adminTok, "Stand", "In", "standin@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	// Case A: Edit while first approvalWaiting is still pending -> only 1 email sent (no double-queue).
	rA1 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-05-03","end":"2027-05-04","timeOffTypeId":"`+typeID+`"}`)
	if rA1.Code != 201 {
		t.Fatalf("rA1: %d %s", rA1.Code, rA1.Body.String())
	}
	var cA1 struct{ ID int64 }
	_ = json.Unmarshal(rA1.Body.Bytes(), &cA1)
	rA2 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-05-03","end":"2027-05-05","timeOffTypeId":"`+typeID+`","previousRequest":"`+formatInt(cA1.ID)+`"}`)
	if rA2.Code != 201 {
		t.Fatalf("rA2: %d %s", rA2.Code, rA2.Body.String())
	}
	var cA2 struct{ ID int64 }
	_ = json.Unmarshal(rA2.Body.Bytes(), &cA2)
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(e.smtp.Messages()); got != 1 {
		t.Fatalf("edit while pending sent %d emails, want 1", got)
	}

	// Case A2: Edit while an approvalWaiting email is MID-FLIGHT (claimed + notification_sent row
	// persisted with sent_at IS NULL before SMTP returns) -> must NOT send a duplicate email!
	rMid1 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-08-02","end":"2027-08-03","timeOffTypeId":"`+typeID+`"}`)
	if rMid1.Code != 201 {
		t.Fatalf("rMid1: %d %s", rMid1.Code, rMid1.Body.String())
	}
	var cMid1 struct{ ID int64 }
	_ = json.Unmarshal(rMid1.Body.Bytes(), &cMid1)
	var midDelivID int64
	var mgrUID string
	if err := e.db.QueryRow(context.Background(),
		`SELECT id FROM notification_deliveries WHERE entity_kind = 'timeOff' AND entity_id = $1 AND kind = $2`,
		cMid1.ID, notifications.KindApprovalWaiting).Scan(&midDelivID); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow(context.Background(),
		`SELECT replace(id::text, '-', '') FROM users WHERE email = 'mgr@example.com'`).Scan(&mgrUID); err != nil {
		t.Fatal(err)
	}
	// Simulate worker having claimed midDelivID and inserted notification_sent with sent_at IS NULL.
	if _, err := e.db.Exec(context.Background(),
		`UPDATE notification_deliveries SET claimed_until = $2, claim_token = 'inflight-tok' WHERE id = $1`,
		midDelivID, e.now.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(context.Background(),
		`INSERT INTO notification_sent (delivery_id, user_id, message_id, sent_at) VALUES ($1, $2, 'inflight-msg', NULL)`,
		midDelivID, mgrUID); err != nil {
		t.Fatal(err)
	}
	beforeMidEdit := len(e.smtp.Messages())
	rMid2 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-08-02","end":"2027-08-04","timeOffTypeId":"`+typeID+`","previousRequest":"`+formatInt(cMid1.ID)+`"}`)
	if rMid2.Code != 201 {
		t.Fatalf("rMid2: %d %s", rMid2.Code, rMid2.Body.String())
	}
	var cMid2 struct{ ID int64 }
	_ = json.Unmarshal(rMid2.Body.Bytes(), &cMid2)
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(e.smtp.Messages()) - beforeMidEdit; got != 0 {
		t.Fatalf("edit while email mid-flight sent %d duplicate emails, want 0", got)
	}
	// Clean up mid-flight request so Case C below checks only cB's reminders cleanly.
	if rCancel := e.call("PUT", "/api/v1/time_off/requests/"+formatInt(cMid2.ID)+"/status", empTok, `{"status":"canceled"}`); rCancel.Code != 200 {
		t.Fatalf("cancel rMid2: %d %s", rCancel.Code, rCancel.Body.String())
	}

	// Case B: New decider (stand-in) added after initial send, then employee edits ->
	// manager gets 0 duplicate emails, new stand-in GETS 1 email!
	today := e.now.Format(time.DateOnly)
	if _, err := e.db.Exec(context.Background(),
		`INSERT INTO stand_ins (employee_id, stand_in_id, starts, ends) VALUES ($1::bigint, $2::bigint, $3::text::date, $4::text::date)`,
		mgrID, standInID, today, e.now.AddDate(0, 0, 60).Format(time.DateOnly)); err != nil {
		t.Fatal(err)
	}
	rB := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-05-03","end":"2027-05-06","timeOffTypeId":"`+typeID+`","previousRequest":"`+formatInt(cA2.ID)+`"}`)
	if rB.Code != 201 {
		t.Fatalf("rB: %d %s", rB.Code, rB.Body.String())
	}
	var cB struct{ ID int64 }
	_ = json.Unmarshal(rB.Body.Bytes(), &cB)
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs := e.smtp.Messages()
	if len(msgs) != 2 || msgs[1].To != "standin@example.com" {
		t.Fatalf("edit with new stand-in: want 2 total emails (mgr then standin), got %+v", msgs)
	}

	// Remove stand-in so reminder checks only count manager cleanly.
	if _, err := e.db.Exec(context.Background(), `DELETE FROM stand_ins`); err != nil {
		t.Fatal(err)
	}

	// Case C: Limit of 3 reminders! Advance clock across reminders #1, #2, #3 -> no reminder #4!
	for wantRem := 1; wantRem <= 3; wantRem++ {
		var sched time.Time
		if err := e.db.QueryRow(context.Background(),
			`SELECT scheduled_for FROM notification_deliveries
			 WHERE kind = $1 AND status = 'pending' AND reminder_num = $2`,
			notifications.KindApprovalReminder, wantRem).Scan(&sched); err != nil {
			t.Fatalf("missing pending reminder #%d: %v", wantRem, err)
		}
		e.now = sched.Add(time.Minute)
		if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	var pendingRem int
	if err := e.db.QueryRow(context.Background(),
		`SELECT count(*) FROM notification_deliveries WHERE kind = $1 AND status = 'pending'`,
		notifications.KindApprovalReminder).Scan(&pendingRem); err != nil {
		t.Fatal(err)
	}
	if pendingRem != 0 {
		t.Fatalf("after 3 reminders, found %d pending reminders (want 0)", pendingRem)
	}

	// Case D: Edit AFTER 3rd reminder -> must NOT send another email or schedule a 4th reminder!
	beforeEdit3 := len(e.smtp.Messages())
	rD := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-05-03","end":"2027-05-07","timeOffTypeId":"`+typeID+`","previousRequest":"`+formatInt(cB.ID)+`"}`)
	if rD.Code != 201 {
		t.Fatalf("rD: %d %s", rD.Code, rD.Body.String())
	}
	e.now = e.now.Add(5 * time.Minute)
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := len(e.smtp.Messages()) - beforeEdit3; got != 0 {
		t.Fatalf("edit after 3rd reminder sent %d emails, want 0", got)
	}
	if err := e.db.QueryRow(context.Background(),
		`SELECT count(*) FROM notification_deliveries WHERE kind = $1 AND status = 'pending'`,
		notifications.KindApprovalReminder).Scan(&pendingRem); err != nil {
		t.Fatal(err)
	}
	if pendingRem != 0 {
		t.Fatalf("edit after 3rd reminder scheduled %d pending reminders, want 0", pendingRem)
	}

	// Case E: 2-step approval where manager ALREADY approved step 0, then employee edits ->
	// restarted at step 0, manager MUST receive a fresh email!
	adminID := e.addEmployee(adminTok, "Admin", "Boss", "admin@example.com", "")
	rule := e.call("PUT", "/api/serenehr/1/approval-rules/timeOff", adminTok,
		`{"steps":[{"approvers":[{"kind":"manager"}]},{"approvers":[{"kind":"person","id":"`+adminID+`"}]}]}`)
	if rule.Code != 200 && rule.Code != 204 {
		t.Fatalf("set 2-step rule: %d %s", rule.Code, rule.Body.String())
	}
	rE1 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-06-01","end":"2027-06-02","timeOffTypeId":"`+typeID+`"}`)
	if rE1.Code != 201 {
		t.Fatalf("rE1: %d %s", rE1.Code, rE1.Body.String())
	}
	var cE1 struct{ ID int64 }
	_ = json.Unmarshal(rE1.Body.Bytes(), &cE1)
	e.now = time.Now().UTC().Add(2 * time.Minute)
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Manager approves step 0 -> moves to step 1.
	if dec := e.call("PUT", "/api/v1/time_off/requests/"+formatInt(cE1.ID)+"/status", mgrTok, `{"status":"approved"}`); dec.Code != 200 {
		t.Fatalf("mgr approve step 0: %d %s", dec.Code, dec.Body.String())
	}
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Employee edits while at step 1 -> restarts at step 0 -> manager MUST be emailed again!
	beforeEditStep1 := len(e.smtp.Messages())
	rE2 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-06-01","end":"2027-06-03","timeOffTypeId":"`+typeID+`","previousRequest":"`+formatInt(cE1.ID)+`"}`)
	if rE2.Code != 201 {
		t.Fatalf("rE2: %d %s", rE2.Code, rE2.Body.String())
	}
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	afterMsgs := e.smtp.Messages()[beforeEditStep1:]
	if len(afterMsgs) != 1 || afterMsgs[0].To != "mgr@example.com" {
		t.Fatalf("edit after step-0 approval: want 1 fresh email to mgr@example.com, got %+v", afterMsgs)
	}
}

func TestRetryUpTo24HoursLogPrivacyAndRandomMessageIDs(t *testing.T) {
	e := newEnv(t)
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, _ = e.addUser("mgr@example.com", "Manager", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)

	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-07-05","end":"2027-07-06","timeOffTypeId":"`+typeID+`"}`)
	if r.Code != 201 {
		t.Fatalf("create request: %d %s", r.Code, r.Body.String())
	}

	// Simulate SMTP returning 451 with recipient address in the error text for 8 consecutive tries (~8h).
	e.smtp.Answer("RCPT", "451 <mgr@example.com> temporarily unavailable")
	for i := 0; i < 8; i++ {
		if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
			t.Fatal(err)
		}
		e.now = e.now.Add(65 * time.Minute)
	}
	var status, lastErr, tok1 string
	var attempts int
	if err := e.db.QueryRow(context.Background(),
		`SELECT status, last_error, attempts, message_token FROM notification_deliveries ORDER BY id DESC LIMIT 1`).Scan(
		&status, &lastErr, &attempts, &tok1); err != nil {
		t.Fatal(err)
	}
	if status != "pending" || attempts != 8 {
		t.Fatalf("after 8 tries (~8h): status=%q attempts=%d, want pending and 8", status, attempts)
	}
	if strings.Contains(lastErr, "mgr@example.com") {
		t.Fatalf("last_error leaked recipient email address: %q", lastErr)
	}
	if len(tok1) != 32 {
		t.Fatalf("expected 32-char random message_token, got %q", tok1)
	}

	// Server recovers at ~10h -> delivery succeeds with the persisted random message_token!
	e.smtp.Answer("RCPT", "ok")
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	msgs := e.smtp.Messages()
	if len(msgs) != 1 {
		t.Fatalf("expected 1 email after recovery within 24h, got %d", len(msgs))
	}
	hdr, _, _ := mailtest.Read(t, msgs[0].Data)
	if !strings.Contains(hdr.Get("Message-ID"), tok1) {
		t.Errorf("Message-ID %q does not contain persisted random token %q", hdr.Get("Message-ID"), tok1)
	}

	// Now create a second request whose SMTP stays down past 24h -> must mark failed after 24h!
	e.now = time.Now().UTC().Add(2 * time.Minute)
	r2 := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok,
		`{"status":"requested","start":"2027-07-12","end":"2027-07-13","timeOffTypeId":"`+typeID+`"}`)
	if r2.Code != 201 {
		t.Fatalf("create request 2: %d %s", r2.Code, r2.Body.String())
	}
	e.smtp.Answer("RCPT", "451 down")
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	// Jump 25 hours ahead -> next failed attempt exceeds 24h window and marks failed.
	e.now = e.now.Add(25 * time.Hour)
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	var status2, tok2 string
	if err := e.db.QueryRow(context.Background(),
		`SELECT status, message_token FROM notification_deliveries WHERE kind = $1 ORDER BY id DESC LIMIT 1`,
		notifications.KindApprovalWaiting).Scan(&status2, &tok2); err != nil {
		t.Fatal(err)
	}
	if status2 != "failed" {
		t.Fatalf("delivery after 25h outage = %q, want failed", status2)
	}
	if tok2 == tok1 || len(tok2) != 32 {
		t.Fatalf("expected distinct 32-char random message_token, got tok1=%q tok2=%q", tok1, tok2)
	}
}

// waitingRequest sets up a worker with a manager and asks for time off.
// ask sends the request again as an edit of the one before it.
func (e *env) waitingRequest() (mgrTok string, ask func()) {
	e.t.Helper()
	_, adminTok := e.addUser("admin@example.com", "Admin", true)
	_, mgrTok = e.addUser("mgr@example.com", "Manager", false)
	_, empTok := e.addUser("emp@example.com", "Worker", false)
	mgrID := e.addEmployee(adminTok, "Manager", "One", "mgr@example.com", "")
	empID := e.addEmployee(adminTok, "Worker", "One", "emp@example.com", mgrID)
	typeID := e.setupTimeOff(adminTok, empID)

	var last int64
	ask = func() {
		e.t.Helper()
		body := `{"status":"requested","start":"2027-03-22","end":"2027-03-23","timeOffTypeId":"` + typeID + `"`
		if last != 0 {
			body += `,"previousRequest":"` + formatInt(last) + `"`
		}
		r := e.call("PUT", "/api/v1/employees/"+empID+"/time_off/request", empTok, body+"}")
		if r.Code != 201 {
			e.t.Fatalf("ask for time off: %d %s", r.Code, r.Body.String())
		}
		var made struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &made); err != nil {
			e.t.Fatal(err)
		}
		last = made.ID
	}
	ask()
	return mgrTok, ask
}

func (e *env) process() {
	e.t.Helper()
	if _, err := e.svc.ProcessOnce(context.Background()); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) exec(sql string, args ...any) {
	e.t.Helper()
	tag, err := e.db.Exec(context.Background(), sql, args...)
	if err != nil {
		e.t.Fatal(err)
	}
	if tag.RowsAffected() != 1 {
		e.t.Fatalf("%s changed %d rows, want 1", sql, tag.RowsAffected())
	}
}

func (e *env) wantEmails(want int, when string) {
	e.t.Helper()
	if got := len(e.smtp.Messages()); got != want {
		e.t.Fatalf("%s: %d emails, want %d", when, got, want)
	}
}

func TestEditAfterFailedEmailStillSends(t *testing.T) {
	e := newEnv(t)
	_, ask := e.waitingRequest()
	e.smtp.Answer("RCPT", "451 try later")
	e.process()
	ask()
	e.smtp.Answer("RCPT", "ok")
	e.process()
	e.wantEmails(1, "edit after a failed try")
	ask()
	e.process()
	e.wantEmails(1, "another edit after the email went out")
}

// An edit can come while a worker is sending. Nobody knows yet whether that email goes out.
func TestEditWhileSending(t *testing.T) {
	for _, edits := range []int{1, 2} {
		for _, arrived := range []bool{true, false} {
			name := "Fails"
			want := 1
			if arrived {
				name, want = "Arrives", 0
			}
			t.Run(name+strconv.Itoa(edits), func(t *testing.T) {
				e := newEnv(t)
				_, ask := e.waitingRequest()
				claimedUntil := e.now.Add(2 * time.Minute)
				e.exec(`UPDATE notification_deliveries SET claimed_until = $1, claim_token = 'sending'`, claimedUntil)
				e.exec(`INSERT INTO notification_sent (delivery_id, user_id, message_id)
				        SELECT d.id, u.id, 'n1-sending' FROM notification_deliveries d, users u WHERE u.email = 'mgr@example.com'`)
				for range edits {
					ask()
				}
				e.process()
				e.wantEmails(0, "while the first worker is sending")
				if arrived {
					e.exec(`UPDATE notification_sent SET sent_at = $1
					        WHERE delivery_id = (SELECT min(id) FROM notification_deliveries)`, e.now)
				}
				e.now = claimedUntil.Add(time.Second)
				e.process()
				e.wantEmails(want, "after the first worker's claim ran out")
			})
		}
	}
}

func (e *env) wantNotifications(userEmail string, total, unread int) {
	e.t.Helper()
	var gotTotal, gotUnread int
	if err := e.db.QueryRow(context.Background(),
		`SELECT count(*), count(*) FILTER (WHERE n.read_at IS NULL)
		 FROM notifications n JOIN users u ON u.id = n.user_id WHERE u.email = $1`,
		userEmail).Scan(&gotTotal, &gotUnread); err != nil {
		e.t.Fatal(err)
	}
	if gotTotal != total || gotUnread != unread {
		e.t.Fatalf("%s has %d notifications, %d unread; want %d and %d", userEmail, gotTotal, gotUnread, total, unread)
	}
}

func TestReadNotificationStaysReadWhenEmailRetries(t *testing.T) {
	e := newEnv(t)
	mgrTok, _ := e.waitingRequest()
	e.smtp.Answer("RCPT", "451 try later")
	readAll := func() {
		t.Helper()
		if r := e.call("POST", "/api/serenehr/1/notifications/read-all", mgrTok, ""); r.Code != 200 {
			t.Fatalf("read all: %d %s", r.Code, r.Body.String())
		}
	}
	// Read before the worker's first try, and then between tries.
	readAll()
	for range 3 {
		e.process()
		e.now = e.now.Add(65 * time.Minute)
	}
	e.wantNotifications("mgr@example.com", 1, 0)

	// A reminder is new, but its own retries aren't.
	e.smtp.Answer("RCPT", "ok")
	e.process()
	var at time.Time
	if err := e.db.QueryRow(context.Background(),
		`SELECT scheduled_for FROM notification_deliveries WHERE kind = $1 AND status = 'pending'`,
		notifications.KindApprovalReminder).Scan(&at); err != nil {
		t.Fatal(err)
	}
	e.smtp.Answer("RCPT", "451 try later")
	e.now = at.Add(time.Minute)
	e.process()
	e.wantNotifications("mgr@example.com", 2, 1)
	readAll()
	e.now = e.now.Add(65 * time.Minute)
	e.process()
	e.wantNotifications("mgr@example.com", 2, 0)
}

func TestDeadlineNotifiesOnceWhenEmailRetries(t *testing.T) {
	e := newEnv(t)
	userID, _ := e.addUser("worker@example.com", "Worker", false)
	due := e.now.AddDate(0, 0, 1)
	if err := pgx.BeginFunc(context.Background(), e.db, func(tx pgx.Tx) error {
		return notifications.ScheduleDeadline(context.Background(), tx, userID, "checklist", 1,
			due.Format(time.DateOnly), "/", time.UTC, e.now)
	}); err != nil {
		t.Fatal(err)
	}
	e.smtp.Answer("RCPT", "451 try later")
	e.now = time.Date(due.Year(), due.Month(), due.Day(), 9, 1, 0, 0, time.UTC)
	for range 3 {
		e.process()
		e.now = e.now.Add(65 * time.Minute)
	}
	e.wantNotifications("worker@example.com", 1, 1)
}

func formatInt(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func parseInt(s string) int64 {
	var n int64
	_ = json.Unmarshal([]byte(s), &n)
	return n
}
